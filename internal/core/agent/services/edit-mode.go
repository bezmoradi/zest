package services

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

func (r *Runner) AcceptingEdits() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.acceptEdits || r.acceptFlag
}

func (r *Runner) SetEditMode(_ context.Context, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if on != r.acceptEdits && r.deps.Journal != nil {
		entry := session.Entry{Type: session.RecordEditModeChanged, RunID: r.activeRun, AcceptEdits: on}
		if err := r.deps.Journal.Append(entry); err != nil {
			return fmt.Errorf("recording the session journal: %w", err)
		}
	}
	r.acceptEdits = on
	if !on {
		r.acceptFlag = false
	}
	return nil
}

func (r *Runner) editMode() permission.EditMode {
	r.mu.Lock()
	defer r.mu.Unlock()
	return domain.EditModeFor(r.acceptEdits, r.acceptFlag)
}

func (r *Runner) setActiveRun(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activeRun = id
}
