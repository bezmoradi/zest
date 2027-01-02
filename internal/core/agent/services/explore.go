package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

var errHelpersOverBudget = errors.New("the run reached its spending limit while explore helpers worked")

type exploreHelpers struct {
	mu     sync.Mutex
	issued int
	open   map[string]*exploreHelper
}

type exploreHelper struct {
	mu     sync.Mutex
	id     string
	runner *Runner
	sink   *exploreSink
}

func (hs *exploreHelpers) newID() string {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	hs.issued++
	return fmt.Sprintf("%s%d", domain.ExploreHelperPrefix, hs.issued)
}

func (hs *exploreHelpers) add(h *exploreHelper) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	if hs.open == nil {
		hs.open = map[string]*exploreHelper{}
	}
	hs.open[h.id] = h
}

func (hs *exploreHelpers) find(id string) (*exploreHelper, string) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	if h, ok := hs.open[id]; ok {
		return h, ""
	}
	return nil, hs.missing(id)
}

func (hs *exploreHelpers) close(id string) string {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	if _, ok := hs.open[id]; !ok {
		return hs.missing(id)
	}
	delete(hs.open, id)
	return ""
}

func (hs *exploreHelpers) missing(id string) string {
	if n, ok := domain.ExploreHelperNumber(id); ok && n <= hs.issued {
		return domain.ExploreHelperClosed(id)
	}
	return domain.ExploreHelperUnknown(id)
}

func (hs *exploreHelpers) closeAll() []string {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	ids := make([]string, 0, len(hs.open))
	for id := range hs.open {
		ids = append(ids, id)
	}
	clear(hs.open)
	slices.SortFunc(ids, domain.CompareExploreHelpers)
	return ids
}

func (r *Runner) closeHelpers() error {
	ids := r.helpers.closeAll()
	if len(ids) == 0 {
		return nil
	}
	return r.emit(domain.Event{Kind: domain.EventNotice, Text: domain.ExploreHelpersClosedNotice(ids)})
}

func (rn *run) explore(ctx context.Context, callID string, a permission.Action) domain.ExploreResult {
	switch a.HelperOp {
	case permission.HelperClose:
		return domain.ExploreResult{Helper: a.Helper, Op: a.HelperOp, Refused: rn.helpers.close(a.Helper)}
	case permission.HelperFollowUp:
		h, refused := rn.helpers.find(a.Helper)
		if refused != "" {
			return domain.ExploreResult{Helper: a.Helper, Op: a.HelperOp, Refused: refused}
		}
		return rn.ask(ctx, callID, h, a)
	}
	sink := &exploreSink{outer: rn}
	h := &exploreHelper{id: a.Helper, sink: sink}
	h.runner = rn.helper(helperRun{
		model:        rn.cfg.ExploreModel,
		tools:        rn.deps.ExploreTools,
		approver:     rn.deps.ExploreApprover,
		sink:         sink,
		system:       domain.ExploreSystemPrompt(rn.cfg.SessionRoot),
		parentCallID: callID,
		neverAsks:    domain.ExploreNeverAsks,
		instructions: rn.deps.Instructions,
		filters:      true,
		toolRecords:  true,
	})
	rn.helpers.add(h)
	return rn.ask(ctx, callID, h, a)
}

var _ ports.ExploreModelSwitch = (*Runner)(nil)

func (r *Runner) SetExploreModel(model string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy() {
		return ErrBusy
	}
	r.cfg.ExploreModel = model
	return nil
}

func (rn *run) ask(ctx context.Context, callID string, h *exploreHelper, a permission.Action) domain.ExploreResult {
	h.mu.Lock()
	defer h.mu.Unlock()
	if rn.cfg.OneAtATime && rn.helpersLeft > 0 {
		if err := rn.emit(domain.Event{Kind: domain.EventHelpersWaiting, HelpersLeft: rn.helpersLeft}); err != nil {
			return domain.ExploreResult{Helper: h.id, Op: a.HelperOp, End: outputError(err)}
		}
	}
	rn.usageMu.Lock()
	limits := rn.budget.HelperLimits()
	rn.usageMu.Unlock()
	h.runner.SetLimits(rn.maxOutputTokens, limits)
	h.runner.nestUnder(rn.id, callID)
	h.sink.start(callID)
	started := time.Now()
	end := h.runner.Run(ctx, domain.Prompt{Text: a.Question})
	if end.ModelNotFound && rn.cfg.ExploreModel != "" {
		end.Message += fmt.Sprintf("; the helpers' model is %s, from explore.model in the config file", rn.cfg.ExploreModel)
	}
	sink := h.sink
	rn.keepHelperEvents(callID, sink.events)
	switch {
	case sink.journalErr != nil:
		end = journalEnd(sink.journalErr)
	case end.Reason == domain.EndCancelled && errors.Is(context.Cause(ctx), errHelpersOverBudget):
		end = domain.RunEnd{Reason: domain.EndLimit, Limit: domain.LimitCost}
	case sink.err != nil && end.Reason != domain.EndCancelled:
		end = outputError(sink.err)
	}
	return domain.ExploreResult{Helper: h.id, Op: a.HelperOp, Answer: sink.answer, Calls: sink.calls, End: end, Limits: limits, Took: time.Since(started), Cost: sink.cost}
}

type exploreSink struct {
	outer      *run
	callID     string
	answer     string
	calls      []string
	cost       conversation.Spent
	events     []domain.Event
	err        error
	journalErr error
}

func (s *exploreSink) start(callID string) {
	s.callID = callID
	s.answer, s.calls, s.cost, s.events, s.err, s.journalErr = "", nil, conversation.Spent{}, nil, nil, nil
}

func (rn *run) keepHelperEvents(callID string, events []domain.Event) {
	if len(events) == 0 {
		return
	}
	rn.usageMu.Lock()
	defer rn.usageMu.Unlock()
	if rn.helperEvents == nil {
		rn.helperEvents = map[string][]domain.Event{}
	}
	rn.helperEvents[callID] = append(rn.helperEvents[callID], events...)
}

func (rn *run) emitHelperEvents(callID string) error {
	rn.usageMu.Lock()
	events := rn.helperEvents[callID]
	delete(rn.helperEvents, callID)
	rn.usageMu.Unlock()
	for _, ev := range events {
		ev.ParentCallID = callID
		if err := rn.emit(ev); err != nil {
			return &outputFailure{err}
		}
	}
	return nil
}

func (s *exploreSink) Emit(ev domain.Event) error {
	switch ev.Kind {
	case domain.EventUsage:
		return s.count(ev)
	case domain.EventActionRequested:
		s.calls = append(s.calls, exploreCall(ev.Action))
	case domain.EventAssistantText:
		s.answer = ev.Text
	case domain.EventExtensionRun, domain.EventExtensionIO, domain.EventDoorLine:
		s.events = append(s.events, ev)
	case domain.EventWaiting:
		ev.ParentCallID = s.callID
		s.err = s.outer.emitBesideHelpers(ev)
		return s.err
	}
	return nil
}

func (rn *run) emitBesideHelpers(ev domain.Event) error {
	rn.usageMu.Lock()
	defer rn.usageMu.Unlock()
	return rn.emit(ev)
}

func (s *exploreSink) count(ev domain.Event) error {
	rn := s.outer
	rn.usageMu.Lock()
	defer rn.usageMu.Unlock()
	s.cost = s.cost.Add(ev.Usage.Spent())
	if err := rn.recordUsage(ev.Usage); err != nil {
		s.journalErr = err
		return err
	}
	if err := rn.countAside(ev.Usage, ""); err != nil {
		s.err = err
		return err
	}
	if rn.stopHelpers != nil && rn.budget.OverCost() {
		rn.stopHelpers(errHelpersOverBudget)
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
