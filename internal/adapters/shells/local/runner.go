package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
	"golang.org/x/sys/unix"
)

const (
	gateScript     = `IFS= read -r g <&3; exec 3<&-; [ "$g" = go ] || exit 125; exec "$@"`
	gateName       = "zest"
	versionScript  = `printf %s "$BASH_VERSION"`
	versionTimeout = 10 * time.Second
	defaultGrace   = 2 * time.Second
	killWait       = 500 * time.Millisecond
	pollInterval   = 20 * time.Millisecond
)

type Config struct {
	Executable  string
	SessionRoot string
}

type Runner struct {
	cfg  Config
	mu   sync.Mutex
	info *domain.ShellInfo
	live map[int]struct{}
}

var _ ports.ShellRunner = (*Runner)(nil)

var (
	setupOnce sync.Once
	setupErr  error

	procMu sync.Mutex
	shells = map[int]struct{}{}
)

func New(cfg Config) *Runner {
	return &Runner{cfg: cfg, live: map[int]struct{}{}}
}

func (r *Runner) KillActive() {
	procMu.Lock()
	defer procMu.Unlock()
	for pgid := range r.live {
		_ = signalGroup(pgid, syscall.SIGKILL)
	}
	killAdopted(shells, false)
}

func (r *Runner) start(cmd *exec.Cmd) error {
	procMu.Lock()
	defer procMu.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	r.live[cmd.Process.Pid] = struct{}{}
	shells[cmd.Process.Pid] = struct{}{}
	return nil
}

func (r *Runner) finished(pid int) {
	procMu.Lock()
	defer procMu.Unlock()
	delete(r.live, pid)
	delete(shells, pid)
	killAdopted(shells, true)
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
	root, err := canonical(r.cfg.SessionRoot)
	if err != nil {
		return "", fmt.Errorf("resolve session root: %w", err)
	}
	found, err := exec.LookPath(r.cfg.Executable)
	if err != nil {
		return "", fmt.Errorf("find shell %q: %w", r.cfg.Executable, err)
	}
	abs, err := filepath.Abs(found)
	if err != nil {
		return "", fmt.Errorf("resolve shell %q: %w", found, err)
	}
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve shell %q: %w", abs, err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("resolve session root: %w", err)
	}
	for _, p := range []string{abs, path} {
		if within(root, p) || insideByIdentity(rootInfo, p) {
			return "", fmt.Errorf("refusing shell %s: it is inside the session root %s", p, root)
		}
	}
	return path, nil
}

func insideByIdentity(root os.FileInfo, path string) bool {
	dir := filepath.Dir(path)
	for {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, root) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

func canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (r *Runner) shellVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, path, "-c", versionScript)
	cmd.Env = []string{}
	cmd.Stdout = &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = time.Second
	if err := r.start(cmd); err != nil {
		return "", fmt.Errorf("get version of shell %s: %w", path, err)
	}
	err := cmd.Wait()
	r.finished(cmd.Process.Pid)
	if err != nil {
		return "", fmt.Errorf("get version of shell %s: %w", path, err)
	}
	if out.Len() == 0 {
		return "", fmt.Errorf("shell %s reports no bash version", path)
	}
	return out.String(), nil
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
	program, marker, err := programArgs(info.Path, opts)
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
	defer func() { _ = gateWrite.Close() }()

	var copies *fullCopy
	if opts.SaveOutput != nil {
		copies = &fullCopy{save: opts.SaveOutput}
	}
	stdout := newCapture(opts.MaxOutputBytes, copies)
	stderr := newCapture(opts.MaxOutputBytes, copies)
	var termAt atomic.Int64
	var cancelled atomic.Bool
	cmd := exec.CommandContext(runCtx, info.Path, append([]string{"-c", gateScript, gateName}, program...)...)
	cmd.Dir = opts.Dir
	cmd.Env = append([]string{}, opts.Env...)
	if opts.Stdin != nil {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.ExtraFiles = []*os.File{gateRead}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = defaultGrace
	cmd.Cancel = func() error {
		cancelled.Store(true)
		termAt.CompareAndSwap(0, time.Now().UnixNano())
		return signalGroup(cmd.Process.Pid, syscall.SIGTERM)
	}

	err = r.start(cmd)
	_ = gateRead.Close()
	if err != nil {
		return domain.RunResult{}, fmt.Errorf("start shell %s: %w", info.Path, err)
	}
	started := time.Now()
	pgid := cmd.Process.Pid

	gateErr := release(pgid, launched, gateWrite)
	waitErr := cmd.Wait()
	duration := time.Since(started)
	r.stopGroup(pgid, &termAt)
	r.finished(pgid)
	if gateErr != nil {
		return domain.RunResult{}, gateErr
	}

	state := cmd.ProcessState
	if state == nil {
		return domain.RunResult{}, fmt.Errorf("wait for shell: %w", waitErr)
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
	if marker != "" {
		if err := domain.StartFailure(result, marker); err != nil {
			return domain.RunResult{}, err
		}
	}
	return result, nil
}

func release(pgid int, launched func(domain.Launch) error, gate io.WriteCloser) error {
	start, err := processStartTime(pgid)
	if err != nil {
		err = fmt.Errorf("read start time of process %d: %w", pgid, err)
	} else if hookErr := launched(domain.Launch{PGID: pgid, StartTime: start}); hookErr != nil {
		err = fmt.Errorf("launch hook: %w", hookErr)
	}
	line := "go\n"
	if err != nil {
		line = "no\n"
	}
	_, _ = io.WriteString(gate, line)
	_ = gate.Close()
	return err
}

func programArgs(shell string, opts domain.RunOptions) ([]string, string, error) {
	switch {
	case opts.Command != "" && len(opts.Args) > 0:
		return nil, "", errors.New("run command: both a command line and an argument list are set")
	case len(opts.Args) > 0:
		marker, err := domain.StartMarker()
		if err != nil {
			return nil, "", err
		}
		return append([]string{shell, "-c", domain.ArgsScript, gateName, marker}, opts.Args...), marker, nil
	case opts.Command != "":
		return []string{shell, "-c", "--", opts.Command}, "", nil
	}
	return nil, "", errors.New("run command: no command line or argument list is set")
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

func (r *Runner) stopGroup(pgid int, termAt *atomic.Int64) {
	if !groupAlive(pgid) {
		return
	}
	if termAt.CompareAndSwap(0, time.Now().UnixNano()) {
		_ = signalGroup(pgid, syscall.SIGTERM)
	}
	deadline := time.Unix(0, termAt.Load()).Add(defaultGrace)
	for time.Now().Before(deadline) {
		time.Sleep(pollInterval)
		if !groupAlive(pgid) {
			return
		}
	}
	_ = signalGroup(pgid, syscall.SIGKILL)
	deadline = time.Now().Add(killWait)
	for time.Now().Before(deadline) && groupAlive(pgid) {
		time.Sleep(pollInterval)
	}
}

func signalGroup(pgid int, sig syscall.Signal) error {
	err := syscall.Kill(-pgid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
