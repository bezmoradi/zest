package container

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
)

type HostShells interface {
	ports.BackgroundShells
	Stopping(id, why string) error
	StopWith(id, why string) (domain.ShellOutput, error)
	StopAll() error
	KillAll() error
	Reserve(n int)
}

type Background struct {
	runner *Runner
	host   HostShells
	mu     sync.Mutex
	names  map[string]string
	lines  map[string]string
}

var _ ports.BackgroundShells = (*Background)(nil)

func NewBackground(runner *Runner, host HostShells) *Background {
	return &Background{runner: runner, host: host, names: map[string]string{}, lines: map[string]string{}}
}

func (b *Background) Start(ctx context.Context, opts domain.RunOptions, launched func(domain.Launch) error) (domain.BackgroundShell, error) {
	r := b.runner
	if err := r.stopped(); err != nil {
		return domain.BackgroundShell{}, err
	}
	if opts.Command == "" || len(opts.Args) > 0 {
		return domain.BackgroundShell{}, errors.New("run command: a background command needs a command line")
	}
	dir, err := r.workdir(opts.Dir)
	if err != nil {
		return domain.BackgroundShell{}, err
	}
	name := containerName(opts.CallID)
	program, _, err := containerProgram(opts)
	if err != nil {
		return domain.BackgroundShell{}, err
	}
	host := opts
	host.Dir = dir
	host.Command = r.commandLine(name, dir, opts, program)
	if err := r.track(name); err != nil {
		return domain.BackgroundShell{}, err
	}
	shell, err := b.host.Start(ctx, host, launched)
	if err != nil {
		r.untrack(name)
		return domain.BackgroundShell{}, errors.Join(err, r.remove(name))
	}
	shell.Command = opts.Command
	b.mu.Lock()
	b.names[shell.ID] = name
	b.lines[shell.ID] = opts.Command
	b.mu.Unlock()
	return shell, nil
}

func (b *Background) Reserve(n int) {
	b.host.Reserve(n)
}

func (b *Background) KillAll() error {
	return b.host.KillAll()
}

func (b *Background) Has(id string) bool {
	return b.host.Has(id)
}

func (b *Background) Done(id string) (<-chan struct{}, error) {
	return b.host.Done(id)
}

func (b *Background) List() []domain.BackgroundShell {
	shells := b.host.List()
	for i := range shells {
		shells[i].Command = b.line(shells[i])
	}
	return shells
}

func (b *Background) line(s domain.BackgroundShell) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if line, ok := b.lines[s.ID]; ok {
		return line
	}
	return s.Command
}

func (b *Background) Output(id string) (domain.ShellOutput, error) {
	out, err := b.host.Output(id)
	if err != nil {
		return out, err
	}
	return b.settle(id, out)
}

func (b *Background) Stop(id string) (domain.ShellOutput, error) {
	return b.StopWith(id, domain.StoppedByTool)
}

func (b *Background) StopWith(id, why string) (domain.ShellOutput, error) {
	if err := b.host.Stopping(id, why); err != nil {
		return domain.ShellOutput{}, err
	}
	killErr := b.kill(id)
	out, err := b.host.StopWith(id, why)
	if err != nil {
		out.Shell.Command = b.line(out.Shell)
		return out, errors.Join(err, killErr)
	}
	out, err = b.settle(id, out)
	return out, errors.Join(err, killErr)
}

func (b *Background) StopAll() error {
	b.mu.Lock()
	ids := make([]string, 0, len(b.names))
	for id := range b.names {
		ids = append(ids, id)
	}
	b.mu.Unlock()
	errs := make([]error, 0, 4*len(ids)+1)
	for _, id := range ids {
		errs = append(errs, b.host.Stopping(id, domain.StoppedAtEnd), b.kill(id))
	}
	errs = append(errs, b.host.StopAll())
	for _, id := range ids {
		breach, err := b.finish(id)
		errs = append(errs, breach, err)
	}
	return errors.Join(errs...)
}

func (b *Background) kill(id string) error {
	b.mu.Lock()
	name, ok := b.names[id]
	b.mu.Unlock()
	if !ok {
		return nil
	}
	return b.runner.remove(name)
}

func (b *Background) settle(id string, out domain.ShellOutput) (domain.ShellOutput, error) {
	out.Shell.Command = b.line(out.Shell)
	if out.Shell.Running {
		return out, nil
	}
	breach, err := b.finish(id)
	if breach != nil {
		out.Text += fmt.Sprintf("\n%v", breach)
	}
	return out, err
}

func (b *Background) finish(id string) (error, error) {
	b.mu.Lock()
	name, ok := b.names[id]
	delete(b.names, id)
	b.mu.Unlock()
	if !ok {
		return nil, nil
	}
	err := b.runner.remove(name)
	b.runner.untrack(name)
	breach := b.runner.recheck(id)
	if breach != nil {
		b.runner.stop(breach)
	}
	return breach, err
}
