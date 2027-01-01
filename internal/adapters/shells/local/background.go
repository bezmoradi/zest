package local

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/adapters/procgroup"
	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
)

const (
	shellIDPrefix = "bg"
	notStarted    = "not started"
	mostNamed     = 5
	stuckWait     = 3 * time.Second
)

type Background struct {
	runner  *Runner
	onPanic func()
	mu      sync.Mutex
	next    int
	shells  map[string]*bgShell
	order   []string
}

var _ ports.BackgroundShells = (*Background)(nil)

type bgShell struct {
	runner  *Runner
	id      string
	command string
	pgid    int
	started time.Time
	termAt  atomic.Int64
	empty   atomic.Bool
	ended   func()
	done    chan struct{}

	mu      sync.Mutex
	ring    []byte
	start   int
	size    int
	total   int64
	lastOut time.Time
	readAt  int64
	end     string
	exit    domain.ShellExit
	stopped string
	left    error
}

func NewBackground(runner *Runner, onPanic func()) *Background {
	return &Background{runner: runner, onPanic: onPanic, shells: map[string]*bgShell{}}
}

func (b *Background) Use(runner *Runner) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runner = runner
}

func (b *Background) current() *Runner {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.runner
}

func (b *Background) Reserve(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next = max(b.next, n)
}

func (b *Background) Start(ctx context.Context, opts domain.RunOptions, launched func(domain.Launch) error) (domain.BackgroundShell, error) {
	r := b.current()
	setupOnce.Do(func() { setupErr = setupProcess() })
	if setupErr != nil {
		return domain.BackgroundShell{}, fmt.Errorf("prepare process for commands: %w", setupErr)
	}
	if launched == nil {
		launched = func(domain.Launch) error { return nil }
	}
	info, err := r.Describe(ctx)
	if err != nil {
		return domain.BackgroundShell{}, err
	}
	if err := checkDir(opts.Dir); err != nil {
		return domain.BackgroundShell{}, err
	}
	plan, err := planLaunch(info.Path, opts)
	if err != nil {
		return domain.BackgroundShell{}, err
	}
	gateRead, gateWrite, err := os.Pipe()
	if err != nil {
		return domain.BackgroundShell{}, fmt.Errorf("create launch gate pipe: %w", err)
	}
	out, err := r.openOutputPipe(ctx)
	if err != nil {
		return domain.BackgroundShell{}, errors.Join(err, closeGate(gateRead), closeGate(gateWrite))
	}
	s := &bgShell{runner: r, command: opts.Command, ended: opts.Ended, done: make(chan struct{})}
	cmd := exec.Command(info.Path, plan.args...)
	cmd.Dir = opts.Dir
	cmd.Env = append([]string{}, opts.Env...)
	cmd.Stdout = out.writer
	cmd.Stderr = out.writer
	cmd.ExtraFiles = []*os.File{gateRead}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = r.start(cmd, true)
	readErr := gateRead.Close()
	if readErr != nil {
		readErr = fmt.Errorf("close the launch gate's read end: %w", readErr)
	}
	if err != nil {
		return domain.BackgroundShell{}, errors.Join(fmt.Errorf("start shell %s: %w", info.Path, err), readErr, closeGate(gateWrite), out.discard())
	}
	go out.drain(s.keep)
	held := errors.Join(readErr, out.closeWriter())
	s.pgid, s.started = cmd.Process.Pid, time.Now()
	b.mu.Lock()
	b.next++
	s.id = shellIDPrefix + strconv.Itoa(b.next)
	b.shells[s.id] = s
	b.order = append(b.order, s.id)
	b.mu.Unlock()
	named := func(l domain.Launch) error {
		l.ShellID = s.id
		return launched(l)
	}
	stoppedFirst, gateErr := release(s.pgid, named, gateWrite, plan.feed, held)
	go b.wait(cmd, s, out)
	if gateErr = errors.Join(stoppedFirst, gateErr); gateErr != nil {
		_, stopErr := b.stop(s, notStarted)
		b.forget(s.id)
		return domain.BackgroundShell{}, errors.Join(gateErr, stopErr)
	}
	return s.info(), nil
}

func (b *Background) wait(cmd *exec.Cmd, s *bgShell, out *outputPipe) {
	defer b.onPanic()
	waitErr := cmd.Wait()
	left, stopErr := s.runner.leftBehind(s.pgid)
	s.empty.Store(!left)
	outErr := waitOutputs(time.Now().Add(defaultGrace), out)
	if left && s.termAt.Load() == 0 {
		left, stopErr = outlives(s.pgid)
	}
	var leftovers map[int]string
	var stillLeft error
	if left {
		var nameErr error
		leftovers, nameErr = groupMembers(s.pgid)
		cause := s.runner.stopGroup(s.pgid, &s.termAt)
		if cause != nil {
			stillLeft, leftovers = leftRunning("what "+s.id+" started", s.pgid, cause), nil
		}
		stopErr = nameErr
	}
	s.empty.Store(!left || stillLeft == nil)
	adopted, finishErr := s.runner.finished(s.pgid)
	end := "ended"
	var exit domain.ShellExit
	if state := cmd.ProcessState; state != nil {
		if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			exit.Signal = unix.SignalName(status.Signal())
		}
		exit.Code, exit.HasCode = state.ExitCode(), exit.Signal == ""
		end = domain.ExitDescription(exit.Code, exit.Signal)
	} else if waitErr != nil {
		end = "ended: " + waitErr.Error()
	}
	end += describeStopped(slices.AppendSeq(slices.Collect(maps.Values(leftovers)), maps.Values(adopted)))
	if outErr != nil {
		end += "; reading its output failed: " + outErr.Error()
	}
	if err := errors.Join(stopErr, finishErr); err != nil {
		end += "; cleaning up after it failed: " + err.Error()
	}
	s.mu.Lock()
	if s.stopped != "" {
		end = s.stopped
	}
	if stillLeft != nil {
		end += ", but " + stillLeft.Error()
	}
	s.end, s.exit, s.left = end, exit, stillLeft
	s.dropReadOutput()
	s.mu.Unlock()
	if s.ended != nil {
		s.ended()
	}
	close(s.done)
}

func describeStopped(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return "; Zest stopped a process it left running: " + names[0]
	}
	return fmt.Sprintf("; Zest stopped %d processes it left running: %s", len(names), someNames(names))
}

func someNames(names []string) string {
	slices.Sort(names)
	if len(names) > mostNamed {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:mostNamed], ", "), len(names)-mostNamed)
	}
	return strings.Join(names, ", ")
}

func (s *bgShell) keep(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total += int64(len(p))
	if len(p) > 0 {
		s.lastOut = time.Now()
	}
	rest := p
	if room := domain.BackgroundBufferBytes - len(s.ring); room > 0 {
		n := min(room, len(rest))
		s.ring = append(growRing(s.ring, n), rest[:n]...)
		s.size = len(s.ring)
		rest = rest[n:]
	}
	if len(rest) == 0 {
		return
	}
	if len(rest) >= len(s.ring) {
		copy(s.ring, rest[len(rest)-len(s.ring):])
		s.start = 0
		return
	}
	n := copy(s.ring[s.start:], rest)
	copy(s.ring, rest[n:])
	s.start = (s.start + len(rest)) % len(s.ring)
}

func growRing(ring []byte, n int) []byte {
	if cap(ring)-len(ring) >= n {
		return ring
	}
	grown := make([]byte, len(ring), min(max(2*cap(ring), len(ring)+n), domain.BackgroundBufferBytes))
	copy(grown, ring)
	return grown
}

func (s *bgShell) dropReadOutput() {
	if s.end != "" && s.readAt == s.total {
		s.ring, s.start, s.size = nil, 0, 0
	}
}

func (s *bgShell) info() domain.BackgroundShell {
	s.mu.Lock()
	defer s.mu.Unlock()
	return domain.BackgroundShell{ID: s.id, Command: s.command, PGID: s.pgid, Started: s.started, Running: s.end == "", End: s.end, Exit: s.exit, LastOutput: s.lastOut}
}

func (s *bgShell) read() domain.ShellOutput {
	s.mu.Lock()
	unread := s.total - s.readAt
	kept := min(unread, int64(s.size))
	out := make([]byte, kept)
	if kept > 0 {
		from := (s.start + s.size - int(kept)) % len(s.ring)
		n := copy(out, s.ring[from:])
		copy(out[n:], s.ring)
	}
	s.readAt = s.total
	s.dropReadOutput()
	s.mu.Unlock()
	return domain.ShellOutput{Shell: s.info(), Text: string(out), Dropped: unread - kept}
}

func (b *Background) lookup(id string) (*bgShell, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s, ok := b.shells[id]
	if !ok {
		return nil, fmt.Errorf("no background shell %s", id)
	}
	return s, nil
}

func (b *Background) Has(id string) bool {
	_, err := b.lookup(id)
	return err == nil
}

func (b *Background) Done(id string) (<-chan struct{}, error) {
	s, err := b.lookup(id)
	if err != nil {
		return nil, err
	}
	return s.done, nil
}

func (b *Background) Output(id string) (domain.ShellOutput, error) {
	s, err := b.lookup(id)
	if err != nil {
		return domain.ShellOutput{}, err
	}
	return s.read(), nil
}

func (b *Background) Stop(id string) (domain.ShellOutput, error) {
	return b.StopWith(id, domain.StoppedByTool)
}

func (b *Background) StopWith(id, why string) (domain.ShellOutput, error) {
	s, err := b.lookup(id)
	if err != nil {
		return domain.ShellOutput{}, err
	}
	return b.stop(s, why)
}

func (s *bgShell) stopping(why string) (running bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	running = s.end == ""
	if running && s.stopped == "" {
		s.stopped = why
	}
	return running
}

func (b *Background) stop(s *bgShell, why string) (domain.ShellOutput, error) {
	if !s.stopping(why) {
		return s.read(), s.leftover()
	}
	var err error
	if !s.empty.Load() {
		err = s.runner.stopGroup(s.pgid, &s.termAt)
	}
	if err == nil {
		<-s.done
		return s.read(), s.leftover()
	}
	select {
	case <-s.done:
		if left := s.leftover(); left != nil {
			return s.read(), left
		}
		return s.read(), fmt.Errorf("stopping %s (process group %d): %w", s.id, s.pgid, err)
	case <-time.After(stuckWait):
	}
	return s.read(), s.leftRunning(err)
}

func (s *bgShell) leftover() error {
	s.mu.Lock()
	left := s.left
	s.mu.Unlock()
	if left == nil {
		return nil
	}
	alive, err := procgroup.Alive(s.pgid)
	if err == nil && !alive {
		return nil
	}
	return errors.Join(left, err)
}

func (s *bgShell) leftRunning(cause error) error {
	s.mu.Lock()
	if s.end == "" {
		s.stopped = ""
	}
	s.mu.Unlock()
	return leftRunning(s.id, s.pgid, cause)
}

func leftRunning(what string, pgid int, cause error) error {
	members, err := groupMembers(pgid)
	named := ""
	if len(members) > 0 {
		named = " (" + someNames(slices.Collect(maps.Values(members))) + ")"
	}
	return errors.Join(fmt.Errorf("%s still runs, since Zest couldn't stop its process group %d%s: %w; end it yourself, such as with sudo kill -KILL -- -%d", what, pgid, named, cause, pgid), err)
}

func (b *Background) forget(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.shells, id)
	b.order = slices.DeleteFunc(b.order, func(other string) bool { return other == id })
}

func (b *Background) List() []domain.BackgroundShell {
	b.mu.Lock()
	ids := append([]string(nil), b.order...)
	shells := make([]*bgShell, 0, len(ids))
	for _, id := range ids {
		shells = append(shells, b.shells[id])
	}
	b.mu.Unlock()
	out := make([]domain.BackgroundShell, 0, len(shells))
	for _, s := range shells {
		out = append(out, s.info())
	}
	return out
}

func (b *Background) StopAll() error {
	b.mu.Lock()
	shells := make([]*bgShell, 0, len(b.shells))
	for _, id := range b.order {
		shells = append(shells, b.shells[id])
	}
	b.mu.Unlock()
	var errs []error
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, s := range shells {
		wg.Go(func() {
			if _, err := b.stop(s, domain.StoppedAtEnd); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				return
			}
			<-s.done
		})
	}
	wg.Wait()
	b.mu.Lock()
	for _, s := range shells {
		delete(b.shells, s.id)
	}
	b.order = slices.DeleteFunc(b.order, func(id string) bool { _, kept := b.shells[id]; return !kept })
	b.mu.Unlock()
	return errors.Join(errs...)
}

func (b *Background) KillAll() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	names := map[int]string{}
	for _, s := range b.shells {
		s.mu.Lock()
		ended := s.end != ""
		s.mu.Unlock()
		if ended || s.empty.Load() {
			continue
		}
		names[s.pgid] = fmt.Sprintf("background shell %s (process group %d)", s.id, s.pgid)
	}
	return procgroup.KillEach(names)
}
