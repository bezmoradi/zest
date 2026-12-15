package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (rn *run) explore(ctx context.Context, callID, question string) domain.ExploreResult {
	sink := &exploreSink{outer: rn}
	limits := rn.budget.HelperLimits()
	inner := rn.helper(helperRun{
		tools:        rn.deps.ExploreTools,
		approver:     rn.deps.ExploreApprover,
		sink:         sink,
		system:       domain.ExploreSystemPrompt(rn.cfg.SessionRoot),
		limits:       limits,
		parentCallID: callID,
		neverAsks:    domain.ExploreNeverAsks,
	})
	end := inner.Run(ctx, domain.Prompt{Text: question})
	switch {
	case sink.journalErr != nil:
		end = journalEnd(sink.journalErr)
	case sink.err != nil && end.Reason != domain.EndCancelled:
		end = outputError(sink.err)
	}
	return domain.ExploreResult{Answer: sink.answer, Calls: sink.calls, End: end, Limits: limits}
}

type exploreSink struct {
	outer      *run
	answer     string
	calls      []string
	err        error
	journalErr error
}

func (s *exploreSink) Emit(ev domain.Event) error {
	switch ev.Kind {
	case domain.EventUsage:
		if err := s.outer.recordUsage(ev.Usage); err != nil {
			s.journalErr = err
			return err
		}
		if err := s.outer.countUsage(ev.Usage); err != nil {
			s.err = err
			return err
		}
	case domain.EventActionRequested:
		s.calls = append(s.calls, exploreCall(ev.Action))
	case domain.EventAssistantText:
		s.answer = ev.Text
	}
	return nil
}

func exploreCall(a permission.Action) string {
	switch a.Kind {
	case permission.ActionRead:
		return "read " + a.Read.Shown
	case permission.ActionSearch:
		return "search " + a.Search.Describe(a.Read.Shown)
	}
	return a.Tool
}
