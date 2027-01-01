package services

import (
	"cmp"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const effortResentNotice = "this model or endpoint takes a new effort level only for the whole conversation, so the prompt cache started over and this request cost more"

func (r *Runner) effortLevels() conversation.Effort {
	return r.effort.After(r.messages, r.effortModel == r.cfg.Model)
}

func (rn *run) tellEffort() error {
	level := cmp.Or(rn.deps.Provider.Effort(), conversation.EffortDefault)
	last := len(rn.messages) - 1
	if last < 0 || rn.nudgePending || !rn.messages[last].SaysSomethingNew() || level == conversation.EffortNow(rn.messages, rn.effort.Start) {
		return nil
	}
	if err := rn.record(session.Entry{Type: session.RecordEffort, Effort: level}); err != nil {
		return err
	}
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.messages[last].Effort = level
	return nil
}
