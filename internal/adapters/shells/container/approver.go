package container

import (
	"context"
	"slices"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const isolatedDetail = "commands run in a container under --isolate"

type Approver struct {
	inner permissionports.Approver
}

var _ permissionports.Approver = Approver{}

func NewApprover(inner permissionports.Approver) Approver {
	return Approver{inner: inner}
}

func (a Approver) Decide(ctx context.Context, req permission.ApprovalRequest) (permission.Decision, error) {
	if req.Action.Kind != permission.ActionCommand || req.OutcomeUnknownRepeat {
		req.Batch = slices.DeleteFunc(slices.Clone(req.Batch), isCommand)
		return a.inner.Decide(ctx, req)
	}
	return permission.Decision{Allowed: true, Source: permission.SourceIsolated, Detail: isolatedDetail}, nil
}

func isCommand(req permission.ApprovalRequest) bool {
	return req.Action.Kind == permission.ActionCommand
}
