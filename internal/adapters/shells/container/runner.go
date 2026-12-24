package container

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	LabelCall       = "zest.call"
	LabelGroup      = "zest.pgid"
	namePrefix      = "zest-"
	tmpfsOptions    = "/tmp:rw,exec,nosuid,nodev,size=512m,mode=1777"
	probeTimeout    = 10 * time.Minute
	staleSource     = "bind source path does not exist"
	refreshPoint    = "/zest-refresh"
	killDelay       = 500 * time.Millisecond
	maxNameID       = 64
	interruptedCall = "interrupted"
	pidsLimit       = 1024
	pidsPrefix      = "pids.max "
	probeScript     = `set -e; : > "$1"; shift; command -v bash; printf '%s\n' "$BASH_VERSION"; p=$(cat /sys/fs/cgroup/pids.max 2>/dev/null || cat /sys/fs/cgroup/pids/pids.max 2>/dev/null) || p=; printf 'pids.max %s\n' "$p"; r=$(stat -c %d .); for m do d=$(stat -c %d "$m" 2>/dev/null) || d=unknown; [ "$d" = "$r" ] || printf 'visible %s\n' "$m"; done`
)

const probeFilePrefix = ".zest-isolate-probe-"

type Config struct {
	Image       string
	SessionRoot string
	Env         []string
	Host        ports.ShellRunner
	Guarded     []string
	Private     []string
	Shared      []string
	StateDir    string
	Pulling     func(runtime, image string) error
}

type Runner struct {
	cfg       Config
	root      string
	rt        Runtime
	fixed     []string
	sources   []string
	readOnly  []string
	gits      map[string]fs.FileMode
	info      domain.ShellInfo
	liveMu    sync.Mutex
	live      map[string]struct{}
	unwatched bool
	brokenMu  sync.Mutex
	broken    error
	recheckMu sync.Mutex
	baseline  string
}

var _ ports.ShellRunner = (*Runner)(nil)

func Start(ctx context.Context, cfg Config) (*Runner, error) {
	if cfg.Host == nil {
		return nil, errors.New("no host shell runner to start the container client with")
	}
	if err := checkImage(cfg.Image); err != nil {
		return nil, err
	}
	if cfg.SessionRoot == "" {
		return nil, errors.New("session root not set")
	}
	root, err := contain.Canonical(cfg.SessionRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve the session root: %w", err)
	}
	if err := checkGuarded(cfg.SessionRoot, root, cfg); err != nil {
		return nil, err
	}
	if err := checkNotRepository(root); err != nil {
		return nil, err
	}
	if err := checkMountPath(root); err != nil {
		return nil, err
	}
	if cfg.StateDir == "" {
		return nil, errors.New("no state folder to keep the project's .git list in")
	}
	baseline := baselinePath(cfg.StateDir, root)
	first, err := scanGit(root)
	if err != nil {
		return nil, err
	}
	if err := checkBaseline(baseline, root, first); err != nil {
		return nil, err
	}
	scan, err := scanGit(root)
	if err != nil {
		return nil, err
	}
	protected, err := protectedPaths(root, scan)
	if err != nil {
		return nil, err
	}
	parents := mountParents(root, protected)
	for _, p := range slices.Concat(protected, parents) {
		if err := checkMountPath(p); err != nil {
			return nil, fmt.Errorf("can't protect a git folder: %w", err)
		}
	}
	rt, err := detect(ctx, root, cfg.Env)
	if err != nil {
		return nil, err
	}
	submounts, err := mountsBeneath(root)
	if err != nil {
		return nil, err
	}
	if !runtimeLeavesOutSubmounts && len(submounts) > 0 {
		return nil, refuse("%s on this system shares a filesystem mounted beneath the project with the container, so it can't leave out the one at %s; unmount it or start Zest in a folder without one", rt, clean(submounts[0]))
	}
	r := &Runner{cfg: cfg, root: root, rt: rt, gits: scan.entries, baseline: baseline, live: map[string]struct{}{}, readOnly: protected}
	r.fixed = fixedArgs(rt, root, parents, protected)
	r.sources = append([]string{root}, protected...)
	if err := r.announcePull(ctx); err != nil {
		return nil, err
	}
	info, err := r.probe(ctx, submounts)
	if err != nil {
		return nil, err
	}
	r.info = info
	return r, nil
}

func (r *Runner) CheckLeftovers(ctx context.Context, ownCalls []string) error {
	out, err := r.rt.output(ctx, infoTimeout, "ps", "--filter", "label="+LabelCall, "--filter", "volume="+r.root, "--format", `{{.Names}} {{.Label "`+LabelCall+`"}}`)
	if err != nil {
		return fmt.Errorf("looking for commands another Zest session left running in this project: %w", err)
	}
	own := map[string]bool{}
	for _, id := range ownCalls {
		own[safeID(id)] = true
	}
	ownLeftover := false
	r.liveMu.Lock()
	for line := range strings.Lines(out) {
		name, call, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "" {
			continue
		}
		if _, live := r.live[name]; live {
			continue
		}
		if !own[call] {
			r.liveMu.Unlock()
			return fmt.Errorf("container %s still runs a command from another Zest session in this project, and a .git it makes couldn't be checked; stop it with %s rm --force %s once you have looked at it, wait for it to end, or resume the session that started it", clean(name), filepath.Base(r.rt.Path), clean(name))
		}
		ownLeftover = true
	}
	r.unwatched = r.unwatched || ownLeftover
	r.liveMu.Unlock()
	if !ownLeftover {
		return nil
	}
	r.recheckMu.Lock()
	defer r.recheckMu.Unlock()
	return saveBaseline(r.baseline, r.gits, true)
}

func (r *Runner) Runtime() Runtime {
	return r.rt
}

func (r *Runner) Image() string {
	return r.cfg.Image
}

func (r *Runner) Describe(context.Context) (domain.ShellInfo, error) {
	return r.info, nil
}

func (r *Runner) Run(ctx context.Context, opts domain.RunOptions, launched func(domain.Launch) error) (domain.RunResult, error) {
	if err := r.stopped(); err != nil {
		return domain.RunResult{}, err
	}
	dir, err := r.workdir(opts.Dir)
	if err != nil {
		return domain.RunResult{}, err
	}
	name := containerName(opts.CallID)
	program, marker, err := containerProgram(opts)
	if err != nil {
		return domain.RunResult{}, err
	}
	host := opts
	host.Dir = dir
	host.Args = nil
	host.Command = r.commandLine(name, dir, opts, program)

	if err := r.track(name); err != nil {
		return domain.RunResult{}, err
	}
	defer r.untrack(name)
	var killMu sync.Mutex
	var killErrs []error
	killContainer := func() {
		if err := r.kill(name); err != nil {
			killMu.Lock()
			killErrs = append(killErrs, err)
			killMu.Unlock()
		}
	}
	cancelled := make(chan struct{})
	stopCancel := context.AfterFunc(ctx, func() {
		defer close(cancelled)
		killContainer()
	})
	var timedOut atomic.Bool
	var timer *time.Timer
	expired := make(chan struct{})
	if opts.Timeout > 0 {
		timer = time.AfterFunc(opts.Timeout+killDelay, func() {
			defer close(expired)
			timedOut.Store(true)
			killContainer()
		})
	}
	result, err := r.cfg.Host.Run(ctx, host, launched)
	result.StoppedLeftovers = false
	if !stopCancel() {
		<-cancelled
	}
	if timer != nil && !timer.Stop() {
		<-expired
	}
	killMu.Lock()
	err = errors.Join(err, errors.Join(killErrs...))
	killMu.Unlock()
	if err != nil || result.Cancelled || result.TimedOut || result.Signal != "" || ctx.Err() != nil || timedOut.Load() {
		err = errors.Join(err, r.remove(name))
	}
	r.untrack(name)
	if breach := r.recheck(opts.CallID); breach != nil {
		r.stop(breach)
		return result, errors.Join(breach, err)
	}
	if err != nil {
		return result, err
	}
	switch {
	case ctx.Err() != nil:
		result.Cancelled, result.TimedOut = true, false
	case timedOut.Load() && !result.Cancelled:
		result.TimedOut = true
	}
	if marker != "" {
		if err := domain.StartFailure(result, marker); errors.Is(err, domain.ErrProgramNotFound) {
			return domain.RunResult{}, domain.ErrNotInContainer
		} else if err != nil {
			return domain.RunResult{}, err
		}
	}
	return result, nil
}

func (r *Runner) KillActive() error {
	r.liveMu.Lock()
	names := make([]string, 0, len(r.live))
	for name := range r.live {
		names = append(names, name)
	}
	r.liveMu.Unlock()
	errs := make([]error, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() { errs[i] = r.remove(name) })
	}
	wg.Wait()
	if len(names) > 0 {
		if breach := r.recheck(interruptedCall); breach != nil {
			r.stop(breach)
			errs = append(errs, breach)
		}
	}
	return errors.Join(errs...)
}

func (r *Runner) stopped() error {
	r.brokenMu.Lock()
	defer r.brokenMu.Unlock()
	return r.broken
}

func (r *Runner) stop(err error) {
	r.brokenMu.Lock()
	defer r.brokenMu.Unlock()
	if r.broken == nil {
		r.broken = err
	}
}

func (r *Runner) track(name string) error {
	r.recheckMu.Lock()
	defer r.recheckMu.Unlock()
	r.liveMu.Lock()
	defer r.liveMu.Unlock()
	if len(r.live) == 0 {
		if err := saveBaseline(r.baseline, r.gits, true); err != nil {
			return err
		}
	}
	r.live[name] = struct{}{}
	return nil
}

func (r *Runner) untrack(name string) {
	r.liveMu.Lock()
	defer r.liveMu.Unlock()
	delete(r.live, name)
}

func (r *Runner) kill(name string) error {
	err := r.rt.control("kill", name)
	if err == nil {
		return nil
	}
	running, lerr := r.rt.listed(name, false)
	if lerr != nil || running {
		return errors.Join(fmt.Errorf("stopping container %s: %w", name, err), lerr)
	}
	return nil
}

func (r *Runner) remove(name string) error {
	err := r.rt.control("rm", "--force", name)
	if err == nil {
		return nil
	}
	exists, lerr := r.rt.listed(name, true)
	if lerr != nil || exists {
		return errors.Join(fmt.Errorf("removing container %s: %w", name, err), lerr)
	}
	return nil
}

func (r *Runner) workdir(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("run command: working directory not set")
	}
	resolved, err := contain.Canonical(dir)
	if err != nil {
		return "", fmt.Errorf("check working directory: %w", err)
	}
	if !contain.Within(r.root, resolved) {
		return "", fmt.Errorf("check working directory: %s is outside the session root %s, which is all the container sees", resolved, r.root)
	}
	return resolved, nil
}

func (r *Runner) commandLine(name, dir string, opts domain.RunOptions, program []string) string {
	args := []string{"exec", quote(r.rt.Path), "run", "--rm", "--name", quote(name), "--pull=never"}
	if opts.Stdin != nil {
		args = append(args, "--interactive")
	}
	for _, a := range r.fixed {
		args = append(args, quote(a))
	}
	args = append(args,
		"--workdir", quote(dir),
		"--label", quote(LabelCall+"="+safeID(opts.CallID)),
		"--label", `"`+LabelGroup+`=$$"`,
		"--entrypoint", quote(r.info.Path),
		quote(r.cfg.Image))
	for _, a := range program {
		args = append(args, quote(a))
	}
	return strings.Join(args, " ")
}

func containerProgram(opts domain.RunOptions) ([]string, string, error) {
	switch {
	case opts.Command != "" && len(opts.Args) > 0:
		return nil, "", errors.New("run command: both a command line and an argument list are set")
	case len(opts.Args) > 0:
		marker, err := domain.StartMarker()
		if err != nil {
			return nil, "", err
		}
		return append([]string{"-c", domain.ArgsScript, "zest", marker}, opts.Args...), marker, nil
	case opts.Command != "":
		return []string{"-c", "--", opts.Command}, "", nil
	}
	return nil, "", errors.New("run command: no command line or argument list is set")
}

func (r *Runner) announcePull(ctx context.Context) error {
	_, err := r.rt.output(ctx, infoTimeout, "image", "inspect", "--format", "{{.Id}}", r.cfg.Image)
	switch {
	case ctx.Err() != nil:
		return err
	case err == nil, errors.Is(err, errTimedOut):
		return nil
	}
	return r.cfg.Pulling(filepath.Base(r.rt.Path), r.cfg.Image)
}

func (r *Runner) OutsideRepository() (string, error) {
	for dir := r.root; ; dir = filepath.Dir(dir) {
		dotGit := filepath.Join(dir, ".git")
		info, err := os.Stat(dotGit)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return "", fmt.Errorf("checking %s, which may be the repository the project is in: %w", dotGit, err)
		case info.Mode().IsRegular():
			gitdir, named, err := gitdirIn(dotGit)
			if err != nil || !named {
				return "", err
			}
			real, ok := contain.RealPath(gitdir)
			if ok && contain.Within(r.root, real) {
				return "", nil
			}
			return filepath.Clean(gitdir), nil
		case looksLikeGitDir(dotGit):
			if dir == r.root {
				return "", nil
			}
			return dotGit, nil
		}
		if filepath.Dir(dir) == dir {
			return "", nil
		}
	}
}

func (r *Runner) probe(ctx context.Context, submounts []string) (_ domain.ShellInfo, err error) {
	suffix := randomHex()
	name := namePrefix + "probe-" + suffix
	if err := removeProbeLeftovers(r.root); err != nil {
		return domain.ShellInfo{}, err
	}
	file := filepath.Join(r.root, probeFilePrefix+suffix)
	args := []string{"run", "--rm", "--pull=missing"}
	args = append(args, r.fixed...)
	args = append(args, "--workdir", r.root, "--entrypoint", "bash", r.cfg.Image, "-c", "--", probeScript, "zest-probe", file)
	args = append(args, submounts...)
	defer func() {
		if rerr := os.Remove(file); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing the probe container's file %s: %w", file, rerr))
		}
	}()
	out, runErr := r.rt.output(ctx, probeTimeout, slices.Concat([]string{args[0], "--name", name}, args[1:])...)
	if runErr != nil && strings.Contains(runErr.Error(), staleSource) {
		if err := r.remove(name); err != nil {
			return domain.ShellInfo{}, err
		}
		refreshErr := r.refresh(ctx)
		name += "-retry"
		out, runErr = r.rt.output(ctx, probeTimeout, slices.Concat([]string{args[0], "--name", name}, args[1:])...)
		if runErr != nil {
			runErr = errors.Join(runErr, refreshErr)
		}
	}
	if runErr != nil {
		return domain.ShellInfo{}, errors.Join(fmt.Errorf("the probe container from %s didn't run with the isolation settings on %s: %w", r.cfg.Image, r.rt, runErr), r.remove(name))
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 || !filepath.IsAbs(lines[0]) || strings.TrimSpace(lines[1]) == "" {
		return domain.ShellInfo{}, fmt.Errorf("the probe container from %s didn't report a bash path and version (got %q), so the image needs bash", r.cfg.Image, clean(out))
	}
	if err := r.checkPidsLimit(lines[2:]); err != nil {
		return domain.ShellInfo{}, err
	}
	for _, line := range lines[3:] {
		if mount, ok := strings.CutPrefix(line, "visible "); ok {
			return domain.ShellInfo{}, fmt.Errorf("%s can't leave out the filesystem mounted at %s beneath the project, so a command could reach it", r.rt, clean(mount))
		}
	}
	if err := checkOwner(file); err != nil {
		return domain.ShellInfo{}, fmt.Errorf("the probe container's file %s: %w", file, err)
	}
	path, version := clean(lines[0]), clean(lines[1])
	if path != lines[0] || strings.ContainsRune(path, ' ') {
		return domain.ShellInfo{}, fmt.Errorf("the probe container from %s reported an unusable bash path %q", r.cfg.Image, path)
	}
	return domain.ShellInfo{Path: path, Version: version}, nil
}

func (r *Runner) checkPidsLimit(rest []string) error {
	if len(rest) == 0 {
		return fmt.Errorf("the probe container from %s didn't report its process limit", r.cfg.Image)
	}
	value, ok := strings.CutPrefix(rest[0], pidsPrefix)
	switch {
	case !ok:
		return fmt.Errorf("the probe container from %s didn't report its process limit (got %q)", r.cfg.Image, clean(rest[0]))
	case value == "":
		return fmt.Errorf("%s shows the container no pids.max, so Zest can't see that the process limit of %d holds, as on a runtime without the pids controller; a command could start processes without bound", r.rt, pidsLimit)
	case value != strconv.Itoa(pidsLimit):
		return fmt.Errorf("%s dropped the process limit of %d (the container's pids.max is %q), as a rootless runtime on cgroup v1 does, so a command could start processes without bound", r.rt, pidsLimit, clean(value))
	}
	return nil
}

func checkOwner(file string) error {
	info, err := os.Lstat(file)
	if err != nil {
		return fmt.Errorf("not found on this machine after the container wrote it: %w", err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("its owner can't be read")
	}
	uid, _ := hostUser()
	if int(st.Uid) != uid {
		return fmt.Errorf("it belongs to user ID %d, not to you (%d), so files a command writes wouldn't be yours", st.Uid, uid)
	}
	return nil
}

func (r *Runner) ReadOnlyPaths() []string { return slices.Clone(r.readOnly) }

func fixedArgs(rt Runtime, root string, parents, protected []string) []string {
	args := []string{
		"--network", "none",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--init",
		"--read-only",
		"--pids-limit", strconv.Itoa(pidsLimit),
		"--cgroupns", "private",
		"--log-driver", "none",
		"--tmpfs", tmpfsOptions,
		"--env", "HOME=/tmp",
		"--env", "LANG=C.UTF-8",
		"--env", "TERM=dumb",
	}
	for _, kv := range domain.CommandVariables() {
		args = append(args, "--env", kv)
	}
	uid, gid := hostUser()
	switch {
	case rt.Flavor == FlavorPodman && rt.Rootless:
		args = append(args, "--userns=keep-id")
	case rt.Rootless:
	default:
		args = append(args, "--user", strconv.Itoa(uid)+":"+strconv.Itoa(gid))
	}
	args = append(args, "--mount", bindMount(rt, root, false))
	for _, p := range parents {
		args = append(args, "--mount", bindMount(rt, p, false))
	}
	for _, p := range protected {
		args = append(args, "--mount", bindMount(rt, p, true))
	}
	return args
}

func checkGuarded(given, root string, cfg Config) error {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("check the session root: %w", err)
	}
	roots := []string{root}
	if abs, err := filepath.Abs(given); err == nil {
		roots = append(roots, abs)
	}
	holds := func(g string) bool {
		if slices.ContainsFunc(roots, func(r string) bool { return contain.Within(r, g) }) {
			return true
		}
		return contain.UnderByIdentity(g, rootInfo)
	}
	for _, g := range cfg.Guarded {
		g, err := filepath.Abs(g)
		if err != nil {
			return fmt.Errorf("check the folders isolated commands must not reach: %w", err)
		}
		if holds(g) {
			return refuse("the session root %s; start Zest in the project's own folder", guardedRelation(root, rootInfo, g, "a folder an isolated command must not reach: your home folder or Zest's own files", "and an isolated command must not reach your home folder or Zest's own files"))
		}
	}
	for _, g := range cfg.Shared {
		g, err := filepath.Abs(g)
		if err != nil {
			return fmt.Errorf("check the temporary and runtime folders: %w", err)
		}
		if holds(g) {
			return refuse("the session root %s; start Zest in the project's own folder", guardedRelation(root, rootInfo, g, "a temporary or runtime folder where other programs keep their sockets, which --network none doesn't block", "a temporary or runtime folder where other programs keep their sockets, which --network none doesn't block"))
		}
	}
	for _, g := range cfg.Private {
		g, err := filepath.Abs(g)
		if err != nil {
			return fmt.Errorf("check Zest's own folders: %w", err)
		}
		info, err := os.Stat(g)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("check Zest's own folder %s: %w", g, err)
		}
		inside := slices.ContainsFunc(roots, func(r string) bool { return contain.Within(g, r) })
		if !inside && err == nil {
			inside = contain.UnderByIdentity(root, info)
		}
		if inside {
			return refuse("the session root %s is inside %s, one of Zest's own folders, where an isolated command could rewrite session journals or settings; start Zest in the project's own folder", root, shownPath(g))
		}
	}
	return nil
}

func guardedRelation(root string, rootInfo fs.FileInfo, guarded, isWhat, holdsWhy string) string {
	shown := shownPath(guarded)
	if info, err := os.Stat(guarded); err == nil && os.SameFile(rootInfo, info) {
		return shown + " is " + isWhat
	}
	return root + " holds " + shown + ", " + holdsWhy
}

func shownPath(path string) string {
	if real, ok := contain.RealPath(path); ok {
		return real
	}
	return path
}

func checkNotRepository(root string) error {
	for dir := root; ; dir = filepath.Dir(dir) {
		if permission.SameName(filepath.Base(dir), ".git") {
			return refuse("the session root %s, which commands must not change; start Zest in the project's own folder", gitFolderRelation(root, dir, "the git folder", "a git folder"))
		}
		if looksLikeGitDir(dir) {
			return refuse("the session root %s git treats as a repository (it holds HEAD, objects and refs), so commands could change it; start Zest in the project's own folder", gitFolderRelation(root, dir, "", "a folder"))
		}
		if filepath.Dir(dir) == dir {
			return nil
		}
	}
}

func gitFolderRelation(root, dir, kind, itself string) string {
	if dir == root {
		return root + " is " + itself
	}
	if kind == "" {
		return root + " is inside " + dir
	}
	return root + " is inside " + kind + " " + dir
}

func looksLikeGitDir(dir string) bool {
	head, err := os.Stat(filepath.Join(dir, "HEAD"))
	if err != nil || !head.Mode().IsRegular() {
		return false
	}
	for _, sub := range []string{"objects", "refs"} {
		if info, err := os.Stat(filepath.Join(dir, sub)); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

func bindMount(rt Runtime, path string, readOnly bool) string {
	spec := "type=bind,source=" + path + ",target=" + path
	if rt.Flavor == FlavorPodman {
		spec += ",bind-nonrecursive"
	} else {
		spec += ",bind-recursive=disabled"
	}
	if readOnly {
		spec += ",readonly"
	}
	return spec
}

func checkImage(image string) error {
	if image == "" {
		return errors.New("no container image is set")
	}
	if strings.HasPrefix(image, "-") {
		return fmt.Errorf("the container image %q starts with a dash", clean(image))
	}
	for _, r := range image {
		if r <= ' ' || r == 0x7f {
			return fmt.Errorf("the container image %q holds a space or a control character", clean(image))
		}
	}
	return nil
}

func containerName(callID string) string {
	return namePrefix + safeID(callID) + "-" + randomHex()
}

func safeID(id string) string {
	var b strings.Builder
	for _, r := range id {
		if b.Len() >= maxNameID {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "call"
	}
	return b.String()
}

func randomHex() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (r *Runner) refresh(ctx context.Context) error {
	var errs []error
	for _, source := range r.sources {
		for dir := filepath.Dir(source); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			rel, err := filepath.Rel(dir, source)
			if err != nil {
				return fmt.Errorf("refreshing the mount of %s: %w", source, err)
			}
			args := []string{"run", "--rm", "--pull=never", "--network", "none", "--cap-drop", "ALL",
				"--security-opt", "no-new-privileges", "--log-driver", "none", "--read-only",
				"--mount", "type=bind,source=" + dir + ",target=" + refreshPoint + ",readonly",
				"--entrypoint", "bash", r.cfg.Image, "-c", `cd -- "$1"`, "zest-refresh", filepath.Join(refreshPoint, rel)}
			_, err = r.rt.output(ctx, controlTimeout, args...)
			if err == nil {
				break
			}
			if !strings.Contains(err.Error(), staleSource) {
				errs = append(errs, fmt.Errorf("refreshing the mount of %s: %w", source, err))
				break
			}
		}
	}
	return errors.Join(errs...)
}

func probeSuffix(s string) bool {
	if len(s) != 8 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil && strings.ToLower(s) == s
}

func removeProbeLeftovers(root string) error {
	names, err := fs.Glob(os.DirFS(root), probeFilePrefix+"*")
	if err != nil {
		return fmt.Errorf("looking for files an interrupted probe left in %s: %w", root, err)
	}
	for _, name := range names {
		name = filepath.Join(root, name)
		info, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("checking %s, which an interrupted probe may have left: %w", name, err)
		}
		if !info.Mode().IsRegular() || !probeSuffix(strings.TrimPrefix(filepath.Base(name), probeFilePrefix)) || time.Since(info.ModTime()) < probeTimeout {
			continue
		}
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing %s, which an interrupted probe left: %w", name, err)
		}
	}
	return nil
}
