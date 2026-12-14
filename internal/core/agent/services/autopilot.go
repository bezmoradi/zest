package services

import (
	"context"
	"fmt"

	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

func (r *Runner) Autopilot() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.autopilot
}

func (r *Runner) SetAutopilot(_ context.Context, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if on != r.autopilot && r.deps.Journal != nil {
		entry := session.Entry{Type: session.RecordAutopilotChanged, RunID: r.activeRun, Autopilot: on}
		if err := r.deps.Journal.Append(entry); err != nil {
			return fmt.Errorf("recording the session journal: %w", err)
		}
	}
	r.autopilot = on
	return nil
}

func (r *Runner) setActiveRun(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activeRun = id
}
