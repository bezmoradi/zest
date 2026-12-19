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
	if detail, denied := g.match(list, req); denied {
		return domain.Decision{Allowed: false, Source: domain.SourceDenyRule, Detail: detail}, nil
	}
	req.DropLater(func(other domain.ApprovalRequest) bool {
		_, denied := g.match(list, other)
		return denied
	})
	return g.inner.Decide(ctx, req)
}

func (g DenyGate) match(list domain.Denylist, req domain.ApprovalRequest) (string, bool) {
	if req.Action.Kind != domain.ActionCommand || len(list.Entries) == 0 {
		return "", false
	}
	return g.check(list, domain.Script{Text: req.Action.Command}, req.SessionRoot, 0)
}

func (g DenyGate) check(list domain.Denylist, script domain.Script, root string, depth int) (string, bool) {
	c := g.classifier.Classify(script, root)
	for _, words := range c.Calls {
		reached := domain.Unwrap(words)
		if entry, denied := list.Match(reached.Commands); denied {
			return entry.String(), true
		}
		for _, nested := range reached.Scripts {
			if depth == domain.MaxShellDepth {
				return domain.DenyNestingDetail, true
			}
			nested.Unknown = c.Shadowed
			if detail, denied := g.check(list, nested, root, depth+1); denied {
				return detail, true
			}
		}
	}
	return "", false
}
