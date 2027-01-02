package gitrepo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	commandTimeout   = 60 * time.Second
	waitDelay        = time.Second
	maxOutputBytes   = 64 << 20
	maxErrorBytes    = 512
	maxPathspecBytes = 128 << 10
	emptyTree        = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	answeredNo       = 1
	statusDeleted    = "deleted"

	outsideRepository = "fatal: not a git repository (or any"
)

var repositoryConfigs = map[string]string{"local": ".git/config", "worktree": ".git/config.worktree"}

var gitLFSFilters = map[string][]string{
	"filter.lfs.clean":   {"git-lfs clean -- %f"},
	"filter.lfs.smudge":  {"git-lfs smudge -- %f", "git-lfs smudge --skip -- %f"},
	"filter.lfs.process": {"git-lfs filter-process", "git-lfs filter-process --skip"},
}

type scan struct {
	domain.ReviewChange
	mergeBase      string
	noCommitsAhead bool
}

type Finder struct {
	Env  func() []string
	Home string
	Own  func(abs string) bool
	Git  func(ctx context.Context, root string) (string, error)
}

var _ ports.ChangeFinder = Finder{}

type git struct {
	path string
	dir  string
	env  []string
}

func (f Finder) Find(ctx context.Context, root string, target domain.ReviewTarget) (domain.ReviewChange, error) {
	if target.File != "" {
		return f.wholeFile(root, target)
	}
	env, err := execution.HardenGit(f.Env())
	if err != nil {
		return domain.ReviewChange{}, err
	}
	path, err := f.Git(ctx, root)
	if err != nil {
		return domain.ReviewChange{}, err
	}
	g := git{path: path, dir: root, env: append(env, "LC_ALL=C", "LANGUAGE=")}
	top, said, code, err := g.output(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return domain.ReviewChange{}, err
	}
	if code != 0 {
		return domain.ReviewChange{}, g.unusable(said, code)
	}
	g.dir = strings.TrimRight(top, "\n")
	if _, err := f.Git(ctx, g.dir); err != nil {
		return domain.ReviewChange{}, err
	}
	if err := g.refuseFilters(ctx); err != nil {
		return domain.ReviewChange{}, err
	}
	c := scan{Top: g.dir}
	head, err := g.head(ctx)
	if err != nil {
		return domain.ReviewChange{}, err
	}
	base := emptyTree
	if head == "" {
		c.NoCommits = true
	} else {
		c.Head = shortHash(head)
		merging, err := g.merging(ctx)
		if err != nil {
			return domain.ReviewChange{}, err
		}
		c.Merging = merging
		if target.Uncommitted {
			c.Uncommitted, base = true, head
		} else if base, err = g.findBase(ctx, &c); err != nil {
			return domain.ReviewChange{}, err
		}
	}
	c.mergeBase = base
	if err := g.collect(ctx, &c, f.Own); err != nil {
		return domain.ReviewChange{}, err
	}
	if len(c.Files) == 0 {
		if c.Uncommitted {
			return domain.ReviewChange{}, domain.RefuseReview("`/review uncommitted` found nothing to review: nothing is uncommitted or new. `/review` alone reviews what the branch has that main doesn't.")
		}
		if c.noCommitsAhead || c.NoCommits {
			return domain.ReviewChange{}, domain.RefuseReview("`/review` found nothing to review: this branch has no commits main lacks, and no uncommitted or new files.")
		}
		return domain.ReviewChange{}, domain.RefuseReview("`/review` found nothing to review: the commits this branch has leave every file as it is on main, and nothing is uncommitted or new.")
	}
	return c.ReviewChange, nil
}

func (g git) unusable(said string, code int) error {
	if strings.HasPrefix(said, outsideRepository) {
		return domain.RefuseReview("`/review` needs a git repository, and this folder isn't in one")
	}
	reason, _, _ := strings.Cut(strings.TrimPrefix(said, "fatal: "), "\n")
	if reason == "" {
		return g.failed("rev-parse --show-toplevel", code)
	}
	return domain.RefuseReview("`/review` can't use this folder's git repository; git says: %s", reason)
}

func (g git) refuseFilters(ctx context.Context) error {
	out, found, err := g.asks(ctx, "config", "config", "--includes", "--show-scope", "-z", "--get-regexp", `^filter\..*\.(clean|smudge|process)$`)
	if err != nil || !found {
		return err
	}
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		file, ok := repositoryConfigs[fields[i]]
		key, value, _ := strings.Cut(fields[i+1], "\n")
		if !ok || key == "" || slices.Contains(gitLFSFilters[key], value) {
			continue
		}
		return domain.RefuseReview("`/review` won't read this change: %s sets %s to %s, a program git would run on the change's files. Leave the filter in place, since one such as git-crypt's keeps files from being committed as plain text, and review the change another way", file, key, value)
	}
	return nil
}

func (g git) findBase(ctx context.Context, c *scan) (string, error) {
	remotesOut, _, err := g.run(ctx, "remote")
	if err != nil {
		return "", err
	}
	remotes := strings.Fields(remotesOut)
	var tried []string
	try := func(name, ref string) (bool, error) {
		tried = append(tried, name)
		hash, found, err := g.asks(ctx, "rev-parse "+ref, "rev-parse", "-q", "--verify", ref+"^{commit}")
		if err != nil || !found {
			return false, err
		}
		c.Base, c.BaseCommit = name, shortHash(hash)
		return true, nil
	}
	remote := ""
	switch {
	case slices.Contains(remotes, "origin"):
		remote = "origin"
	case len(remotes) > 0:
		remote = g.trackedRemote(ctx, remotes)
	}
	if remote != "" {
		c.Remote = true
		if name, ok := g.remoteHead(ctx, remote); ok {
			if found, err := try(name, "refs/remotes/"+name); err != nil || found {
				return g.mergeBase(ctx, c, "refs/remotes/"+name, err)
			}
		} else {
			tried = append(tried, remote+"/HEAD")
		}
		for _, b := range []string{"main", "master"} {
			if found, err := try(remote+"/"+b, "refs/remotes/"+remote+"/"+b); err != nil || found {
				return g.mergeBase(ctx, c, "refs/remotes/"+remote+"/"+b, err)
			}
		}
		shallow, err := g.shallow(ctx)
		if err != nil {
			return "", err
		}
		deepen := ""
		if shallow {
			deepen = "--unshallow "
		}
		return "", domain.RefuseReview("`/review` can't find main: it tried %s. Run `git fetch %s%s main:refs/remotes/%s/main` to get it. If your main branch has another name, fetch that one and run `git remote set-head %s <name>`. `/review uncommitted` reviews only what isn't committed yet, and needs no main", strings.Join(tried, ", "), deepen, remote, remote, remote)
	}
	for _, b := range []string{"main", "master"} {
		if found, err := try(b, "refs/heads/"+b); err != nil || found {
			return g.mergeBase(ctx, c, "refs/heads/"+b, err)
		}
	}
	return "", domain.RefuseReview("`/review` can't find main: this repository has no remote, and no local branch main or master. Create one, such as with `git branch main <commit>`. `/review uncommitted` reviews only what isn't committed yet, and needs no main")
}

func (g git) shallow(ctx context.Context) (bool, error) {
	out, code, err := g.run(ctx, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return false, err
	}
	if code != 0 {
		return false, g.failed("rev-parse --is-shallow-repository", code)
	}
	return strings.TrimSpace(out) == "true", nil
}

func (g git) trackedRemote(ctx context.Context, remotes []string) string {
	branch, code, err := g.run(ctx, "symbolic-ref", "-q", "--short", "HEAD")
	if err == nil && code == 0 {
		name, code, err := g.run(ctx, "config", "--get", "branch."+strings.TrimSpace(branch)+".remote")
		if err == nil && code == 0 && slices.Contains(remotes, strings.TrimSpace(name)) {
			return strings.TrimSpace(name)
		}
	}
	if len(remotes) == 1 {
		return remotes[0]
	}
	return ""
}

func (g git) remoteHead(ctx context.Context, remote string) (string, bool) {
	out, code, err := g.run(ctx, "symbolic-ref", "-q", "--short", "refs/remotes/"+remote+"/HEAD")
	if err != nil || code != 0 {
		return "", false
	}
	return strings.TrimSpace(out), true
}

func (g git) mergeBase(ctx context.Context, c *scan, ref string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if c.Remote {
		c.Fetched, c.FetchKnown = g.fetchedAt(ctx, ref)
	}
	out, shared, err := g.asks(ctx, "merge-base", "merge-base", ref, "HEAD")
	if err != nil {
		return "", err
	}
	if !shared {
		shallow, err := g.shallow(ctx)
		if err != nil {
			return "", err
		}
		if shallow {
			from := ""
			if remote, _, _ := strings.Cut(c.Base, "/"); c.Remote {
				from = " " + remote
			}
			return "", domain.RefuseReview("`/review` can't find where this branch split off %s, since this clone is shallow: it holds only the newest commits. Run `git fetch --unshallow%s`, then run `/review` again", c.Base, from)
		}
		c.NoShared = true
		return emptyTree, nil
	}
	mb := strings.TrimSpace(out)
	ahead, code, err := g.run(ctx, "rev-list", "--count", mb+"..HEAD")
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", g.failed("rev-list", code)
	}
	c.noCommitsAhead = strings.TrimSpace(ahead) == "0"
	return mb, nil
}

func (g git) fetchedAt(ctx context.Context, ref string) (time.Time, bool) {
	path, code, err := g.run(ctx, "rev-parse", "--git-path", "FETCH_HEAD")
	if err == nil && code == 0 {
		p := strings.TrimSpace(path)
		if !filepath.IsAbs(p) {
			p = filepath.Join(g.dir, p)
		}
		if info, err := os.Stat(p); err == nil {
			return info.ModTime(), true
		}
	}
	out, code, err := g.run(ctx, "log", "-g", "-1", "--format=%ct", ref)
	if err != nil || code != 0 {
		return time.Time{}, false
	}
	var secs int64
	if _, err := fmt.Sscan(strings.TrimSpace(out), &secs); err != nil || secs <= 0 {
		return time.Time{}, false
	}
	return time.Unix(secs, 0), true
}

var lockFiles = []string{
	"Cargo.lock", "Gemfile.lock", "Pipfile.lock", "bun.lock", "composer.lock", "deno.lock", "flake.lock", "go.sum", "mix.lock",
	"npm-shrinkwrap.json", "package-lock.json", "packages.lock.json", "pdm.lock", "pnpm-lock.yaml", "poetry.lock", "pubspec.lock", "uv.lock", "yarn.lock",
}

func lockFile(path string) bool {
	return slices.Contains(lockFiles, filepath.Base(path))
}

func (g git) collect(ctx context.Context, c *scan, own func(string) bool) error {
	var files []domain.ReviewFile
	if !c.NoCommits {
		out, code, err := g.run(ctx, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=dirty", "--name-status", "-z", c.mergeBase)
		if err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("git diff failed in %s", g.dir)
		}
		fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
		for i := 0; i+1 < len(fields); i += 2 {
			files = append(files, domain.ReviewFile{Path: fields[i+1], Status: statusName(fields[i])})
		}
	}
	args := []string{"ls-files", "--others", "--exclude-standard", "-z"}
	if c.NoCommits {
		args = []string{"ls-files", "--cached", "--others", "--exclude-standard", "-z"}
	}
	out, code, err := g.run(ctx, args...)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("git ls-files failed in %s", g.dir)
	}
	var untracked []string
	for path := range strings.SplitSeq(out, "\x00") {
		if path != "" && !slices.ContainsFunc(files, func(f domain.ReviewFile) bool { return f.Path == path }) {
			untracked = append(untracked, path)
			files = append(files, domain.ReviewFile{Path: path, Status: "new"})
		}
	}
	slices.SortFunc(files, func(a, b domain.ReviewFile) int { return strings.Compare(a.Path, b.Path) })
	c.Hashes = map[string]string{}
	var kept []string
	for _, f := range files {
		switch {
		case own != nil && own(filepath.Join(g.dir, f.Path)):
			c.Own = append(c.Own, f.Path)
		case permission.SecretName(f.Path):
			c.Secret = append(c.Secret, f.Path)
		default:
			kept = append(kept, f.Path)
		}
		c.Hashes[f.Path] = fileHash(filepath.Join(g.dir, f.Path))
	}
	c.Files = files
	if code := slices.DeleteFunc(slices.Clone(kept), lockFile); len(code) > 0 {
		c.Locks = slices.DeleteFunc(slices.Clone(kept), func(path string) bool { return !lockFile(path) })
		kept = code
	}
	var diff strings.Builder
	if !c.NoCommits {
		keptSet := make(map[string]bool, len(kept))
		for _, path := range kept {
			keptSet[path] = true
		}
		untrackedSet := make(map[string]bool, len(untracked))
		for _, path := range untracked {
			untrackedSet[path] = true
		}
		var specs []string
		for _, f := range files {
			if keptSet[f.Path] && !untrackedSet[f.Path] {
				specs = append(specs, ":(literal)"+f.Path)
			}
		}
		for _, batch := range pathBatches(specs, maxPathspecBytes) {
			args := append([]string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=dirty", "--submodule=short", "--no-color", c.mergeBase, "--"}, batch...)
			out, code, err := g.run(ctx, args...)
			if err != nil {
				return err
			}
			if code != 0 {
				return fmt.Errorf("git diff failed in %s", g.dir)
			}
			diff.WriteString(out)
			if diff.Len() > maxOutputBytes {
				return fmt.Errorf("the change's diff is over %d MiB, more than a review reads", maxOutputBytes>>20)
			}
		}
	}
	for _, path := range untracked {
		if !slices.Contains(kept, path) {
			continue
		}
		info, err := os.Lstat(filepath.Join(g.dir, path))
		switch {
		case err != nil:
			continue
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(filepath.Join(g.dir, path))
			if err != nil {
				continue
			}
			diff.WriteString(newLinkDiff(path, target))
		case info.Mode().IsRegular():
			out, _, err := g.run(ctx, "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color", "--", "/dev/null", path)
			if err != nil {
				return err
			}
			diff.WriteString(out)
		}
		if diff.Len() > maxOutputBytes {
			return fmt.Errorf("the change's diff is over %d MiB, more than a review reads", maxOutputBytes>>20)
		}
	}
	c.Content = diff.String()
	return nil
}

func (f Finder) Moved(ctx context.Context, c domain.ReviewChange) (string, []string, error) {
	if c.File != "" {
		return "", f.movedFile(c), nil
	}
	var changed []string
	for _, file := range c.Files {
		if fileHash(filepath.Join(c.Top, file.Path)) != c.Hashes[file.Path] {
			changed = append(changed, file.Path)
		}
	}
	env, err := execution.HardenGit(f.Env())
	if err != nil {
		return "", changed, err
	}
	path, err := f.Git(ctx, c.Top)
	if err != nil {
		return "", changed, err
	}
	head, err := git{path: path, dir: c.Top, env: env}.head(ctx)
	if head != "" {
		head = shortHash(head)
	}
	return head, changed, err
}

func (Finder) Nowhere(c domain.ReviewChange, sessionRoot string, findings []domain.ReviewFinding) (nowhere map[int]string, err error) {
	start, err := filepath.EvalSymlinks(sessionRoot)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(c.Top)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	out := map[int]string{}
	for i, f := range findings {
		if path, line, ok := f.PathAndLine(); ok {
			if why := missing(root, c, pathsInRepository(c.Top, start, path), line); why != "" {
				out[i] = why
			}
		}
	}
	return out, nil
}

func pathsInRepository(top, start, path string) []string {
	if !filepath.IsAbs(path) {
		return slices.Compact([]string{filepath.Clean(path), relativeTo(top, filepath.Join(start, path))})
	}
	return []string{relativeTo(top, path)}
}

func relativeTo(top, path string) string {
	rel, err := filepath.Rel(top, path)
	if err != nil {
		return path
	}
	return rel
}

func missing(root *os.Root, c domain.ReviewChange, paths []string, line int) string {
	why := ""
	for _, path := range paths {
		deleted := func(f domain.ReviewFile) bool { return f.Path == path && f.Status == statusDeleted }
		if !filepath.IsLocal(path) {
			continue
		}
		if slices.ContainsFunc(c.Files, deleted) {
			return ""
		}
		lines, err := countLines(root, path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if why == "" {
				why = domain.NoSuchFile
			}
		case err != nil || line <= lines:
			return ""
		default:
			why = domain.PastTheEnd(lines)
		}
	}
	return why
}

func countLines(root *os.Root, path string) (lines int, err error) {
	info, err := root.Stat(path)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("%s isn't a regular file", path)
	}
	f, err := root.Open(path)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	var counted domain.LineCounter
	if _, err := io.Copy(&counted, f); err != nil {
		return 0, err
	}
	return counted.Lines(), nil
}

func (g git) merging(ctx context.Context) (bool, error) {
	_, found, err := g.asks(ctx, "rev-parse MERGE_HEAD", "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return found, err
}

func (g git) head(ctx context.Context) (string, error) {
	out, _, err := g.asks(ctx, "rev-parse HEAD", "rev-parse", "-q", "--verify", "HEAD^{commit}")
	return strings.TrimSpace(out), err
}

func (g git) asks(ctx context.Context, name string, args ...string) (string, bool, error) {
	out, code, err := g.run(ctx, args...)
	switch {
	case err != nil:
		return "", false, err
	case code == 0:
		return out, true, nil
	case code == answeredNo:
		return "", false, nil
	}
	return "", false, g.failed(name, code)
}

func (g git) failed(name string, code int) error {
	return fmt.Errorf("git %s exited with code %d in %s", name, code, g.dir)
}

func pathBatches(specs []string, maxBytes int) [][]string {
	var batches [][]string
	start, size := 0, 0
	for i, spec := range specs {
		if i > start && size+len(spec)+1 > maxBytes {
			batches = append(batches, specs[start:i])
			start, size = i, 0
		}
		size += len(spec) + 1
	}
	if start < len(specs) {
		batches = append(batches, specs[start:])
	}
	return batches
}

func newLinkDiff(path, target string) string {
	a, b := diffPath("a/"+path), diffPath("b/"+path)
	return "diff --git " + a + " " + b + "\nnew file mode 120000\n--- /dev/null\n+++ " + b +
		"\n@@ -0,0 +1 @@\n+" + diffPath(target) + "\n\\ No newline at end of file\n"
}

func diffPath(p string) string {
	if strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '"' || r == '\\' }) {
		return strconv.Quote(p)
	}
	return p
}

func statusName(code string) string {
	switch {
	case strings.HasPrefix(code, "A"):
		return "new"
	case strings.HasPrefix(code, "D"):
		return statusDeleted
	case strings.HasPrefix(code, "T"):
		return "type changed"
	}
	return "modified"
}

func shortHash(out string) string {
	h := strings.TrimSpace(out)
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func fileHash(path string) string {
	info, err := os.Lstat(path)
	if err != nil {
		return "missing"
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return "unreadable"
		}
		sum := sha256.Sum256([]byte(target))
		return "link " + hex.EncodeToString(sum[:])
	case !info.Mode().IsRegular():
		return "not a file " + info.Mode().Type().String()
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "unreadable"
	}
	h := sha256.New()
	opened, statErr := f.Stat()
	var copyErr error
	if statErr == nil && opened.Mode().IsRegular() {
		_, copyErr = io.Copy(h, f)
	}
	closeErr := f.Close()
	if statErr != nil || !opened.Mode().IsRegular() || copyErr != nil || closeErr != nil {
		return "unreadable"
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (g git) run(ctx context.Context, args ...string) (string, int, error) {
	out, _, code, err := g.output(ctx, args...)
	return out, code, err
}

func (g git) output(ctx context.Context, args ...string) (stdout, said string, code int, err error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	full := append([]string{"-c", "core.quotePath=false", "-c", "diff.noprefix=false", "-c", "color.ui=false", "-c", "log.showSignature=false", "-c", "submodule.recurse=false"}, args...)
	cmd := exec.CommandContext(ctx, g.path, full...)
	cmd.Dir = g.dir
	cmd.Env = g.env
	cmd.WaitDelay = waitDelay
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{buf: &stderr, max: maxErrorBytes}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", 0, fmt.Errorf("run git: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return "", "", 0, fmt.Errorf("run git: %w", err)
	}
	out, readErr := io.ReadAll(io.LimitReader(pipe, maxOutputBytes+1))
	if len(out) > maxOutputBytes {
		cancel()
	}
	waitErr := cmd.Wait()
	switch {
	case len(out) > maxOutputBytes:
		return "", "", 0, fmt.Errorf("git %s printed more than %d MiB, more than a review reads", args[0], maxOutputBytes>>20)
	case readErr != nil:
		return "", "", 0, fmt.Errorf("read git's output: %w", readErr)
	case ctx.Err() != nil:
		return "", "", 0, fmt.Errorf("git %s: %w", args[0], ctx.Err())
	}
	if exit, ok := errors.AsType[*exec.ExitError](waitErr); ok {
		return string(out), stderr.String(), exit.ExitCode(), nil
	}
	if waitErr != nil {
		return "", "", 0, fmt.Errorf("git %s failed: %w", args[0], waitErr)
	}
	return string(out), stderr.String(), 0, nil
}

type limitedWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
