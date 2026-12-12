package services

import (
	"context"
	"slices"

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
	if entry, denied := g.match(list, req); denied {
		return domain.Decision{Allowed: false, Source: domain.SourceDenyRule, Detail: entry.String()}, nil
	}
	req.Batch = slices.DeleteFunc(slices.Clone(req.Batch), func(other domain.ApprovalRequest) bool {
		_, denied := g.match(list, other)
		return denied
	})
	return g.inner.Decide(ctx, req)
}

func (g DenyGate) match(list domain.Denylist, req domain.ApprovalRequest) (domain.Entry, bool) {
	if req.Action.Kind != domain.ActionCommand || len(list.Entries) == 0 {
		return domain.Entry{}, false
	}
	return list.Match(g.classifier.Classify(req.Action.Command, req.SessionRoot).Calls)
}
