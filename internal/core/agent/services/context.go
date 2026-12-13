package services

import (
	"slices"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (rn *run) measure(u conversation.Usage, kept bool) {
	used, _ := u.ContextAfter(kept)
	rn.mu.Lock()
	defer rn.mu.Unlock()
	if kept && u.Compactions > 0 {
		rn.contextFrom = len(rn.messages)
	}
	rn.contextUsed = used
}

func (rn *run) warnOverhead() error {
	if rn.overheadChecked {
		return nil
	}
	rn.overheadChecked = true
	trigger := rn.deps.Provider.CompactionTrigger(rn.cfg.Model)
	texts := []string{rn.cfg.System, rn.cfg.Instructions, rn.cfg.Skills}
	for _, t := range rn.tools {
		texts = append(texts, t.Name, t.Description, string(t.InputSchema))
	}
	overhead := domain.EstimateTextTokens(texts...)
	if trigger == 0 || overhead*2 < trigger {
		return nil
	}
	return rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.OverheadNotice(overhead, trigger)})
}

func (rn *run) nextRequestSize() (int64, int64) {
	from := min(rn.contextFrom, len(rn.messages))
	since := min(rn.measuredLen, len(rn.messages))
	return rn.contextUsed + domain.EstimateTokens(rn.messages[since:]), domain.ImageBytes(rn.messages[from:])
}

func (r *Runner) ContextFill() domain.ContextFill {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fill()
}

func (r *Runner) fill() domain.ContextFill {
	return domain.ContextFill{Used: r.contextUsed, Window: r.deps.Provider.ContextWindow(r.cfg.Model)}
}

func (r *Runner) Context() (domain.ContextSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
		return domain.ContextSnapshot{}, ErrBusy
	}
	from := min(r.contextFrom, len(r.messages))
	snap := domain.ContextSnapshot{
		ContextFill: r.fill(),
		Model:       r.cfg.Model,
		System:      r.cfg.System,
		Tools:       slices.Clone(r.tools),
		Messages:    slices.Clone(r.messages[from:]),
		Compacted:   from > 0,
	}
	if len(r.messages) == 0 || r.resendBlocks {
		snap.Instructions, snap.Skills = r.cfg.Instructions, r.cfg.Skills
	}
	return snap, nil
}
