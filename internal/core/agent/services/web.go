package services

import "github.com/bezmoradi/zest/internal/core/agent/ports"

var _ ports.WebSwitch = (*Runner)(nil)

func (r *Runner) WebOn() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg.Web
}

func (r *Runner) SetWeb(on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy() {
		return ErrBusy
	}
	r.cfg.Web = on
	return nil
}
