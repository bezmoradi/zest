package services

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var _ ports.ModelSwitch = (*Runner)(nil)

func (r *Runner) SetModel(_ context.Context, model string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return ErrBusy
	}
	if model == r.cfg.Model {
		return nil
	}
	if len(r.messages) > 0 {
		if err := r.recordModel(model, ""); err != nil {
			return err
		}
	}
	r.cfg.Model = model
	r.priceNoticeShown = false
	r.noLongerFits = false
	return nil
}

func (r *Runner) recordPendingModel(runID string) error {
	if r.cfg.Model == r.recordedModel {
		return nil
	}
	return r.recordModel(r.cfg.Model, runID)
}

func (r *Runner) recordModel(model, runID string) error {
	if r.deps.Journal != nil {
		if err := r.deps.Journal.Append(session.Entry{Type: session.RecordModelChanged, RunID: runID, Model: model}); err != nil {
			return fmt.Errorf("recording the session journal: %w", err)
		}
	}
	r.recordedModel = model
	return nil
}
