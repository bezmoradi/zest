package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const shutdownGrace = 5 * time.Second

var errClosed = errors.New("the terminal UI has closed")

type Session struct {
	Info   agentdomain.SessionInfo
	Runner agentports.Runner
}

type StartFunc func(model string) (Session, error)

type Config struct {
	In        *os.File
	Out       *os.File
	Sanitizer contracts.Sanitizer
	Model     string
	Yes       bool
	Notices   []string
	Prompt    string
	Kill      func()
}

type UI struct {
	cfg       Config
	mu        sync.Mutex
	program   *tea.Program
	done      chan struct{}
	approvals atomic.Uint64
	forced    atomic.Bool
}

func New(cfg Config) *UI {
	if cfg.Kill == nil {
		cfg.Kill = func() {}
	}
	return &UI{cfg: cfg, done: make(chan struct{})}
}

func (u *UI) Sink() agentports.EventSink {
	return sink{ui: u}
}

func (u *UI) Prompter() permissionports.Prompter {
	return &prompter{ui: u}
}

func (u *UI) Run(ctx context.Context, start StartFunc) (int, error) {
	if start == nil {
		return agentdomain.ExitError, errors.New("tui: no session starter")
	}
	if u.cfg.Sanitizer == nil {
		return agentdomain.ExitError, errors.New("tui: no sanitizer")
	}
	session, err := start(u.cfg.Model)
	if err != nil {
		return agentdomain.ExitError, err
	}
	m := newModel(ctx, u.cfg, start, session)
	opts := []tea.ProgramOption{tea.WithoutSignalHandler()}
	if u.cfg.In != nil {
		opts = append(opts, tea.WithInput(u.cfg.In))
	}
	if u.cfg.Out != nil {
		opts = append(opts, tea.WithOutput(u.cfg.Out))
	}
	p := tea.NewProgram(m, opts...)
	u.mu.Lock()
	u.program = p
	u.mu.Unlock()

	watchDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			p.Send(contextDoneMsg{})
		case <-watchDone:
		}
	}()
	final, runErr := p.Run()
	close(watchDone)
	close(u.done)

	if fm, ok := final.(*model); ok {
		m = fm
	}
	code := m.exitCode
	if m.run != nil {
		m.run.cancel()
		code = agentdomain.ExitInterrupted
		if !waitFor(m.run.done, shutdownGrace) {
			u.cfg.Kill()
		}
	}
	if u.forced.Load() && errors.Is(runErr, tea.ErrProgramKilled) {
		return agentdomain.ExitInterrupted, nil
	}
	if runErr != nil {
		if code == agentdomain.ExitSuccess {
			code = agentdomain.ExitError
		}
		return code, fmt.Errorf("terminal UI: %w", runErr)
	}
	return code, nil
}

func (u *UI) ForceQuit() {
	u.mu.Lock()
	p := u.program
	u.mu.Unlock()
	u.forced.Store(true)
	if p != nil {
		p.Kill()
	}
}

func (u *UI) send(msg tea.Msg) error {
	u.mu.Lock()
	p := u.program
	u.mu.Unlock()
	if p == nil {
		return errClosed
	}
	select {
	case <-u.done:
		return errClosed
	default:
	}
	p.Send(msg)
	return nil
}

func waitFor(done <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}
