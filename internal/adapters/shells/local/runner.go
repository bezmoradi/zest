package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/adapters/procgroup"
	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
)

const (
	gateScript     = `TMOUT= IFS= read -r g <&3; exec 3<&-; [ "$g" = go ] || exit 125; exec "$@"`
	argsGateScript = `TMOUT= IFS= read -r g <&3; [ "$g" = go ] || exit 125; a=(); i=0; while TMOUT= IFS= read -r -d '' x <&3; do a[i++]=$x; done; exec 3<&-; set -- "$1" "${a[@]}"; ` + domain.ArgsScript
	gateName       = "zest"
	noImports      = "-p"
	versionScript  = `printf %s "$BASH_VERSION"`
	versionTimeout = 10 * time.Second

	maxVersionBytes = 256
	defaultGrace    = 2 * time.Second
	pollInterval    = 20 * time.Millisecond
	settleTime      = 100 * time.Millisecond
)

type Config struct {
	Executable  string
	SessionRoot string
	Warn        func(ctx context.Context, message string, args ...any)
	Secrets     func() []string
	SecretMark  string
	Escapes     hide.Escapes
}

type Runner struct {
	cfg  Config
	mu   sync.Mutex
	info *domain.ShellInfo
	live map[int]struct{}

	pipeWarned atomic.Bool
}

var _ ports.ShellRunner = (*Runner)(nil)

var (
	setupOnce sync.Once
	setupErr  error

	errVersionTooLong = errors.New("the answer is too long for a bash version")

	procMu     sync.Mutex
	shells     = map[int]string{}
	background = map[int]struct{}{}
	started    = map[int]struct{}{}
)

type endedCommand struct {
	pid  int
	mark string
}

func New(cfg Config) *Runner {
	return &Runner{cfg: cfg, live: map[int]struct{}{}}
}

func (r *Runner) KillActive() error {
	procMu.Lock()
	defer procMu.Unlock()
	names := map[int]string{}
	for pgid := range r.live {
		names[pgid] = fmt.Sprintf("process group %d", pgid)
	}
	killErr := procgroup.KillEach(names)
	_, adoptedErr := killAdopted(nil)
	return errors.Join(killErr, adoptedErr)
}

func (r *Runner) start(cmd *exec.Cmd, inBackground bool) error {
	procMu.Lock()
	defer procMu.Unlock()
	mark := nextMark()
	if mark != "" {
		cmd.Env = append(cmd.Env, mark)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	r.live[pid] = struct{}{}
	shells[pid] = mark
	started[pid] = struct{}{}
	if inBackground {
		background[pid] = struct{}{}
	}
	return nil
}

func (r *Runner) leftBehind(pgid int) (bool, error) {
	procMu.Lock()
	defer procMu.Unlock()
	alive, err := procgroup.Alive(pgid)
	if !alive {
		delete(r.live, pgid)
	}
	return alive, err
}

func (r *Runner) finished(pid int) (map[int]string, error) {
	procMu.Lock()
	defer procMu.Unlock()
	ended := endedCommand{pid: pid, mark: shells[pid]}
	delete(r.live, pid)
	delete(shells, pid)
	delete(background, pid)
	return killAdopted(&ended)
}

func (r *Runner) Describe(ctx context.Context) (domain.ShellInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.info != nil {
		return *r.info, nil
	}
	path, err := r.resolve()
	if err != nil {
		return domain.ShellInfo{}, err
	}
	version, err := r.shellVersion(ctx, path)
	if err != nil {
		return domain.ShellInfo{}, err
	}
	info := domain.ShellInfo{Path: path, Version: version}
	r.info = &info
	return info, nil
}

func (r *Runner) resolve() (string, error) {
	if r.cfg.SessionRoot == "" {
		return "", errors.New("resolve shell: session root not set")
	}
	root, err := contain.Canonical(r.cfg.SessionRoot)
	if err != nil {
		return "", fmt.Errorf("resolve session root: %w", err)
	}
	abs, path, err := r.find()
	if err != nil {
		return "", err
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("resolve session root: %w", err)
	}
	for _, p := range []string{abs, path} {
		if contain.Holds(root, rootInfo, p) {
			return "", fmt.Errorf("refusing shell %s: it is inside the session root %s", p, root)
		}
	}
	return path, nil
}

func (r *Runner) find() (named, path string, err error) {
	name := r.cfg.Executable
	found, err := exec.LookPath(name)
	switch {
	case errors.Is(err, exec.ErrDot):
		return "", "", fmt.Errorf("PATH finds %q only through a relative folder, which Zest doesn't use", name)
	case errors.Is(err, exec.ErrNotFound):
		return "", "", fmt.Errorf("no program named %q is on PATH", name)
	case errors.Is(err, fs.ErrNotExist):
		return "", "", fmt.Errorf("there is no program at %s", name)
	case err != nil:
		return "", "", fmt.Errorf("%s isn't a program you can run", name)
	}
	abs, err := filepath.Abs(found)
	if err != nil {
		return "", "", fmt.Errorf("resolve shell %q: %w", found, err)
	}
	path, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", "", fmt.Errorf("resolve shell %q: %w", abs, err)
	}
	return abs, path, nil
}

func (r *Runner) Locate() error {
	_, err := r.resolve()
	return err
}

func (r *Runner) CheckBash(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	resolve := r.resolve
	if r.cfg.SessionRoot == "" {
		resolve = func() (string, error) {
			_, path, err := r.find()
			return path, err
		}
	}
	path, err := resolve()
	if err != nil {
		return err
	}
	_, err = r.shellVersion(ctx, path)
	return err
}

type versionOutput struct {
	text    string
	tooLong bool
	stop    context.CancelFunc
}

func (o *versionOutput) Write(p []byte) (int, error) {
	if len(o.text)+len(p) > maxVersionBytes {
		o.tooLong = true
		o.stop()
		return 0, errVersionTooLong
	}
	o.text += string(p)
	return len(p), nil
}

func (r *Runner) shellVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out := versionOutput{stop: cancel}
	cmd := exec.CommandContext(ctx, path, "-c", versionScript)
	cmd.Env = []string{}
	cmd.Stdout = &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = time.Second
	if err := r.start(cmd, false); err != nil {
		return "", fmt.Errorf("get version of shell %s: %w", path, err)
	}
	err := cmd.Wait()
	if _, ferr := r.finished(cmd.Process.Pid); ferr != nil {
		return "", errors.Join(fmt.Errorf("get version of shell %s: %w", path, ferr), err)
	}
	if out.tooLong {
		return "", fmt.Errorf("%s isn't bash", path)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("%s didn't answer within %s when asked for its bash version", path, versionTimeout)
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("asking %s for its bash version stopped: %w", path, ctx.Err())
	}
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return "", fmt.Errorf("get version of shell %s: %w", path, err)
	}
	if err != nil || out.text == "" {
		return "", fmt.Errorf("%s isn't bash", path)
	}
	return out.text, nil
}

func (r *Runner) Run(ctx context.Context, opts domain.RunOptions, launched func(domain.Launch) error) (domain.RunResult, error) {
	setupOnce.Do(func() { setupErr = setupProcess() })
	if setupErr != nil {
		return domain.RunResult{}, fmt.Errorf("prepare process for commands: %w", setupErr)
	}
	if opts.MaxOutputBytes <= 0 {
		return domain.RunResult{}, errors.New("run command: output cap must be positive")
	}
	if launched == nil {
		launched = func(domain.Launch) error { return nil }
	}
	info, err := r.Describe(ctx)
	if err != nil {
		return domain.RunResult{}, err
	}
	if err := checkDir(opts.Dir); err != nil {
		return domain.RunResult{}, err
	}
	plan, err := planLaunch(info.Path, opts)
	if err != nil {
		return domain.RunResult{}, err
	}

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	if opts.Timeout > 0 {
		var stopTimer context.CancelFunc
		runCtx, stopTimer = context.WithTimeout(runCtx, opts.Timeout)
		defer stopTimer()
	}

	gateRead, gateWrite, err := os.Pipe()
	if err != nil {
		return domain.RunResult{}, fmt.Errorf("create launch gate pipe: %w", err)
	}

	var copies *fullCopy
	if opts.SaveOutput != nil {
		copies = &fullCopy{save: opts.SaveOutput}
	}
	limit := max(opts.MaxOutputBytes, opts.CaptureBytes)
	stdout := newCapture(limit, copies)
	stderr := newCapture(limit, copies)
	stdoutPipe, err := r.openOutputPipe(ctx)
	if err != nil {
		return domain.RunResult{}, errors.Join(err, closeGate(gateRead), closeGate(gateWrite))
	}
	stderrPipe, err := r.openOutputPipe(ctx)
	if err != nil {
		return domain.RunResult{}, errors.Join(err, stdoutPipe.discard(), closeGate(gateRead), closeGate(gateWrite))
	}
	var termAt atomic.Int64
	var cancelled atomic.Bool
	cmd := exec.CommandContext(runCtx, info.Path, plan.args...)
	cmd.Dir = opts.Dir
	cmd.Env = append([]string{}, opts.Env...)
	if opts.Stdin != nil {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}
	cmd.Stdout = stdoutPipe.writer
	cmd.Stderr = stderrPipe.writer
	cmd.ExtraFiles = []*os.File{gateRead}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = defaultGrace
	cmd.Cancel = func() error {
		cancelled.Store(true)
		termAt.CompareAndSwap(0, time.Now().UnixNano())
		return procgroup.Terminate(cmd.Process.Pid)
	}

	err = r.start(cmd, false)
	readErr := gateRead.Close()
	if readErr != nil {
		readErr = fmt.Errorf("close the launch gate's read end: %w", readErr)
	}
	if err != nil {
		return domain.RunResult{}, errors.Join(fmt.Errorf("start shell %s: %w", info.Path, err), readErr, closeGate(gateWrite), stdoutPipe.discard(), stderrPipe.discard())
	}
	started := time.Now()
	pgid := cmd.Process.Pid
	go stdoutPipe.drain(stdout.keep)
	go stderrPipe.drain(stderr.keep)
	held := errors.Join(readErr, stdoutPipe.closeWriter(), stderrPipe.closeWriter())

	stoppedFirst, gateErr := release(pgid, launched, gateWrite, plan.feed, held)
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	waitErr, ended := awaitStopped(runCtx, waited)
	if !ended {
		if cause := r.stopGroup(pgid, &termAt); cause != nil {
			go r.finishLater(ctx, pgid, waited)
			outErr := waitOutputs(time.Now(), stdoutPipe, stderrPipe)
			result := domain.RunResult{Stdout: stdout.result(), Stderr: stderr.result(), Duration: time.Since(started), StillRuns: true}
			result.Cancelled = ctx.Err() != nil
			result.TimedOut = !result.Cancelled
			return result, fmt.Errorf("%w: %w", domain.ErrCleanupFailed, errors.Join(leftRunning("the command", pgid, cause), stoppedFirst, gateErr, outErr))
		}
		waitErr = <-waited
	}
	left, leftErr := r.leftBehind(pgid)
	outErr := waitOutputs(drainDeadline(&termAt), stdoutPipe, stderrPipe)
	duration := time.Since(started)
	if left && termAt.Load() == 0 {
		left, leftErr = outlives(pgid)
	}
	stopped := left
	if left {
		if leftErr = r.stopGroup(pgid, &termAt); leftErr != nil {
			stopped, leftErr = false, leftRunning("what the command started", pgid, leftErr)
		}
	}
	adopted, finishErr := r.finished(pgid)
	cleanupErr := errors.Join(leftErr, finishErr)
	if !cancelled.Load() {
		gateErr = errors.Join(stoppedFirst, gateErr)
	}
	if gateErr != nil {
		return domain.RunResult{}, errors.Join(gateErr, outErr, cleanupErr)
	}
	if outErr != nil {
		return domain.RunResult{}, errors.Join(fmt.Errorf("read the command's output: %w", outErr), cleanupErr)
	}

	state := cmd.ProcessState
	if state == nil {
		return domain.RunResult{}, errors.Join(fmt.Errorf("wait for shell: %w", waitErr), cleanupErr)
	}
	result := domain.RunResult{
		ExitCode: state.ExitCode(),
		Stdout:   stdout.result(),
		Stderr:   stderr.result(),
		Duration: duration,
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		result.ExitCode = -1
		result.Signal = unix.SignalName(status.Signal())
	}
	if cancelled.Load() {
		if ctx.Err() != nil {
			result.Cancelled = true
		} else {
			result.TimedOut = true
		}
	}
	result.StoppedLeftovers = (stopped || len(adopted) > 0) && !cancelled.Load()
	if plan.marker != "" {
		if err := domain.StartFailure(result, plan.marker); err != nil {
			return domain.RunResult{}, errors.Join(err, cleanupErr)
		}
	}
	if cleanupErr != nil {
		return result, fmt.Errorf("%w: %w", domain.ErrCleanupFailed, cleanupErr)
	}
	return result, nil
}

func awaitStopped(ctx context.Context, waited <-chan error) (err error, ended bool) {
	select {
	case err := <-waited:
		return err, true
	case <-ctx.Done():
	}
	select {
	case err := <-waited:
		return err, true
	case <-time.After(defaultGrace + stuckWait):
		return nil, false
	}
}

func (r *Runner) finishLater(ctx context.Context, pgid int, waited <-chan error) {
	err := <-waited
	if _, exited := errors.AsType[*exec.ExitError](err); exited {
		err = nil
	}
	if _, ferr := r.finished(pgid); ferr != nil || err != nil {
		r.cfg.Warn(context.WithoutCancel(ctx), "a command Zest couldn't stop ended, but cleaning up after it failed", "error", errors.Join(err, ferr))
	}
}

func release(pgid int, launched func(domain.Launch) error, gate io.WriteCloser, feed []byte, held error) (stoppedFirst, err error) {
	err = held
	if err == nil {
		start, serr := processStartTime(pgid)
		if serr != nil {
			err = fmt.Errorf("read start time of process %d: %w", pgid, serr)
		} else if hookErr := launched(domain.Launch{PGID: pgid, StartTime: start}); hookErr != nil {
			err = fmt.Errorf("launch hook: %w", hookErr)
		}
	}
	line := append([]byte("go\n"), feed...)
	if err != nil {
		line = []byte("no\n")
	}
	if _, werr := gate.Write(line); werr != nil {
		if err == nil && errors.Is(werr, syscall.EPIPE) {
			stoppedFirst = fmt.Errorf("open the launch gate: the command was stopped before it started: %w", werr)
		} else {
			err = errors.Join(err, fmt.Errorf("open the launch gate: %w", werr))
		}
	}
	return stoppedFirst, errors.Join(err, closeGate(gate))
}

func closeGate(gate io.Closer) error {
	if err := gate.Close(); err != nil {
		return fmt.Errorf("close the launch gate: %w", err)
	}
	return nil
}

type launchPlan struct {
	args   []string
	feed   []byte
	marker string
}

func planLaunch(shell string, opts domain.RunOptions) (launchPlan, error) {
	switch {
	case opts.Command != "" && len(opts.Args) > 0:
		return launchPlan{}, errors.New("run command: both a command line and an argument list are set")
	case len(opts.Args) > 0:
		marker, err := domain.StartMarker()
		if err != nil {
			return launchPlan{}, err
		}
		var feed []byte
		for _, arg := range opts.Args {
			if strings.IndexByte(arg, 0) >= 0 {
				return launchPlan{}, errors.New("run command: an argument holds a NUL byte")
			}
			feed = append(append(feed, arg...), 0)
		}
		return launchPlan{args: []string{noImports, "-c", argsGateScript, gateName, marker}, feed: feed, marker: marker}, nil
	case opts.Command != "":
		return launchPlan{args: []string{noImports, "-c", gateScript, gateName, shell, "-c", "--", opts.Command}}, nil
	}
	return launchPlan{}, errors.New("run command: no command line or argument list is set")
}

func checkDir(dir string) error {
	if dir == "" {
		return errors.New("run command: working directory not set")
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("check working directory: %w", err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("check working directory: %s is not a directory", dir)
	}
	return nil
}

func (r *Runner) stopGroup(pgid int, termAt *atomic.Int64) error {
	alive, err := procgroup.Alive(pgid)
	if err != nil || !alive {
		return err
	}
	if termAt.CompareAndSwap(0, time.Now().UnixNano()) {
		if err := procgroup.Terminate(pgid); err != nil {
			return fmt.Errorf("stopping what the command left in process group %d: %w", pgid, err)
		}
	}
	deadline := time.Unix(0, termAt.Load()).Add(defaultGrace)
	for time.Now().Before(deadline) {
		time.Sleep(pollInterval)
		if alive, err := procgroup.Alive(pgid); err != nil || !alive {
			return err
		}
	}
	if err := procgroup.Kill(pgid); err != nil {
		return fmt.Errorf("killing what the command left in process group %d: %w", pgid, err)
	}
	return nil
}

func outlives(pgid int) (bool, error) {
	for deadline := time.Now().Add(settleTime); ; time.Sleep(pollInterval) {
		alive, err := procgroup.Alive(pgid)
		if err != nil || !alive || time.Now().After(deadline) {
			return alive, err
		}
	}
}

func drainDeadline(termAt *atomic.Int64) time.Time {
	deadline := time.Now().Add(defaultGrace)
	if at := termAt.Load(); at != 0 {
		if fromTerm := time.Unix(0, at).Add(defaultGrace); fromTerm.Before(deadline) {
			return fromTerm
		}
	}
	return deadline
}
