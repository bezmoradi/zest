package services

import (
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type progress struct {
	mu      sync.Mutex
	step    domain.BuilderStep
	hooked  domain.BuilderStep
	asking  bool
	started time.Time
	spent   conversation.Spent
	ended   bool
	runEnd  domain.RunEnd
	took    time.Duration
}

func newProgress() *progress {
	return &progress{started: time.Now()}
}

func (p *progress) note(ev domain.Event) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch ev.Kind {
	case domain.EventUsage:
		p.spent = p.spent.Add(ev.Usage.Spent())
	case domain.EventActionRequested:
		p.step = domain.StepOf(ev.Action)
	case domain.EventHookStarted:
		if p.step.Kind != domain.StepHook {
			p.hooked = p.step
		}
		p.step = domain.BuilderStep{Kind: domain.StepHook, What: ev.Hook.Hook.Line()}
	case domain.EventHookRun:
		if p.step.Kind == domain.StepHook {
			p.step = p.hooked
		}
	case domain.EventWaiting:
		p.step = domain.BuilderStep{Kind: domain.StepWaiting, Until: domain.NewRetryWait(ev.Wait).Until}
	case domain.EventUserMessage, domain.EventTextDelta, domain.EventAssistantText, domain.EventActionResult:
		p.step = domain.BuilderStep{Kind: domain.StepThinking}
	}
}

func (p *progress) ask(on bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asking = on
}

func (p *progress) end(end domain.RunEnd) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ended, p.runEnd, p.took = true, end, time.Since(p.started)
}

func (p *progress) look() domain.BuilderWork {
	p.mu.Lock()
	defer p.mu.Unlock()
	w := domain.BuilderWork{Step: p.step, Ended: p.ended, End: p.runEnd, Took: p.took, Spent: p.spent}
	if p.asking {
		w.Step = domain.BuilderStep{Kind: domain.StepAsking}
	}
	if !p.ended {
		w.Took = time.Since(p.started)
	}
	return w
}
