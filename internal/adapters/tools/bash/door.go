package bash

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

type DoorCommands struct {
	cfg Config
}

var _ ports.DoorCommands = (*DoorCommands)(nil)

func NewDoorCommands(cfg Config) *DoorCommands { return &DoorCommands{cfg: cfg} }

func (d *DoorCommands) Run(ctx context.Context, c domain.DoorCommand) (domain.DoorCommandResult, error) {
	if d.cfg.Runner == nil {
		return domain.DoorCommandResult{}, errors.New("an extension's command: no runner is configured")
	}
	if fi, err := os.Stat(c.Dir); err != nil || !fi.IsDir() {
		return domain.DoorCommandResult{}, &domain.DoorError{Code: domain.DoorFailed, Message: "its working folder isn't a folder: " + c.Dir}
	}
	env := d.cfg.Env
	if c.HardenGit {
		hardened, err := execution.HardenGit(env)
		if err != nil {
			return domain.DoorCommandResult{}, err
		}
		env = hardened
	}
	opts := execution.RunOptions{
		CallID: c.CallID, Args: c.Argv, Stdin: []byte(c.Stdin), Dir: c.Dir, Env: env,
		Timeout: c.Timeout, MaxOutputBytes: 2 * c.MaxOutputBytes,
	}
	res, err := d.cfg.Runner.Run(ctx, opts, func(execution.Launch) error { return nil })
	if err != nil {
		return domain.DoorCommandResult{}, fmt.Errorf("an extension's command: %w", err)
	}
	return domain.DoorCommandResult{
		ExitCode: res.ExitCode, Signal: res.Signal, TimedOut: res.TimedOut, Cancelled: res.Cancelled, Duration: res.Duration,
		Stdout: captured(res.Stdout), Stderr: captured(res.Stderr),
	}, nil
}

func captured(c execution.Captured) domain.RawStream {
	return domain.RawStream{Head: string(c.Head), Tail: string(c.Tail), Total: c.Total}
}
