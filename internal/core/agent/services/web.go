package services

import (
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

var _ ports.WebSwitch = (*Runner)(nil)

func (r *Runner) SetWeb(on bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return false, ErrBusy
	}
	r.cfg.Web = on
	return conversation.WebCanChange(r.messages, r.cfg.WebDeclared, on), nil
}

func (r *Runner) WebStaysOff() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !conversation.WebCanChange(r.messages, r.cfg.WebDeclared, true)
}
