package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

type DenyGate struct {
	deny       ports.DenylistStore
	classifier ports.Classifier
	inner      ports.Approver
}

var _ ports.Approver = DenyGate{}

func NewDenyGate(deny ports.DenylistStore, classifier ports.Classifier, inner ports.Approver) DenyGate {
	return DenyGate{deny: deny, classifier: classifier, inner: inner}
}

func (g DenyGate) Decide(ctx context.Context, req domain.ApprovalRequest) (domain.Decision, error) {
	list := g.deny.Denylist()
	if detail, denied := g.match(ctx, list, req); denied {
		return domain.Decision{Allowed: false, Source: domain.SourceDenyRule, Detail: detail}, nil
	}
	req.DropLater(func(other domain.ApprovalRequest) bool {
		_, denied := g.match(ctx, list, other)
		return denied
	})
	return g.inner.Decide(ctx, req)
}

func (g DenyGate) match(ctx context.Context, list domain.Denylist, req domain.ApprovalRequest) (string, bool) {
	if req.Action.Kind != domain.ActionCommand || len(list.Entries) == 0 {
		return "", false
	}
	read := survey(domain.NewEffort(ctx.Done()), g.classifier, req.Action.Script(), req.SessionRoot)
	if ctx.Err() != nil {
		return "", false
	}
	return refusal(list, read)
}

func refusal(list domain.Denylist, s domain.Survey) (string, bool) {
	for _, step := range s.Steps {
		if entry, denied := list.Match(step.Words()); denied {
			return entry.Typed(), true
		}
		for _, inner := range step.Inner {
			if detail, denied := refusal(list, inner); denied {
				return detail, true
			}
		}
	}
	switch {
	case s.TooDeep:
		return domain.DenyNestingDetail, true
	case s.Exhausted:
		return domain.DenyEffortDetail, true
	}
	return "", false
}
