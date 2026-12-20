package bash

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
	if err := unmovedFolder(c.Root, c.Dir); err != nil {
		return domain.DoorCommandResult{}, err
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
		CallID: c.CallID, Args: c.Argv, Stdin: []byte(c.Stdin), Dir: filepath.Join(c.Root, c.Dir), Env: env,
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

func unmovedFolder(root, dir string) error {
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return &domain.DoorError{Code: domain.DoorFailed, Message: "the session root isn't a folder: " + root}
	}
	walked := "."
	for part := range strings.SplitSeq(filepath.ToSlash(dir), "/") {
		if part == "" || part == "." {
			continue
		}
		walked = filepath.Join(walked, part)
		fi, err := os.Lstat(filepath.Join(root, walked))
		if err != nil || !fi.IsDir() {
			return &domain.DoorError{Code: domain.DoorFailed, Message: fmt.Sprintf("its working folder %s changed after it was approved: %s is no longer a folder", dir, walked)}
		}
	}
	return nil
}
