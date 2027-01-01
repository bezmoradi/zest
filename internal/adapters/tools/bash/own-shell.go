package bash

import (
	"context"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

const ownCommandID = "user-command"

type OwnShell struct {
	cfg Config
}

var _ ports.OwnShell = OwnShell{}

func NewOwnShell(cfg Config) OwnShell {
	cfg.Background = nil
	return OwnShell{cfg: cfg}
}

func (s OwnShell) RunOwn(ctx context.Context, command string, limit time.Duration) (domain.Outcome, error) {
	cfg := s.cfg
	cfg.Timeout = limit
	return cfg.execute(ctx, "own command", execution.RunOptions{CallID: ownCommandID, Command: command}, false, domain.ExecHooks{}, "")
}
