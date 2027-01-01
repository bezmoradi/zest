package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var _ ports.ModelSwitch = (*Runner)(nil)

func (r *Runner) Model() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg.Model
}

func (r *Runner) SetModel(_ context.Context, model string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy() {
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
	r.priceNoticeShown, r.sizeNoticeShown = false, false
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
		if _, err := r.deps.Journal.Append(session.Entry{Type: session.RecordModelChanged, RunID: runID, Model: model}); err != nil {
			return r.unsaved(err)
		}
	}
	r.recordedModel = model
	return nil
}
