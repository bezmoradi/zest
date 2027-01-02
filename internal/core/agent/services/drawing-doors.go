package services

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const NeverAsks = "what an extension draws on the screen never asks the user"

type DrawingDoors struct {
	approver    permissionports.Approver
	networkUses int
}

var _ ports.DoorKeeper = (*DrawingDoors)(nil)

func NewDrawingDoors(approver permissionports.Approver) *DrawingDoors {
	return &DrawingDoors{approver: approver}
}

func DrawingScope(scope domain.DoorScope, readOnly bool) domain.DoorScope {
	scope.Closed = domain.ClosedDoors(scope.Kind, readOnly, false)
	return scope
}

func (d *DrawingDoors) NetworkUses() int { return d.networkUses }

func drawingRefuses() *domain.DoorError {
	return &domain.DoorError{Code: domain.DoorDenied, Message: domain.DrawingRefuses}
}

func (d *DrawingDoors) Exec(context.Context, domain.DoorScope, domain.DoorExec) (domain.DoorExecResult, error) {
	return domain.DoorExecResult{Refused: drawingRefuses()}, nil
}

func (d *DrawingDoors) Model(context.Context, domain.DoorScope, domain.DoorModel) (domain.DoorModelResult, error) {
	return domain.DoorModelResult{Refused: drawingRefuses()}, nil
}

func (d *DrawingDoors) Ask(context.Context, domain.DoorScope, domain.UserQuestion) (domain.DoorAnswer, error) {
	return domain.DoorAnswer{Refused: &domain.DoorError{Code: domain.DoorNoUser, Message: NeverAsks}}, nil
}

func (d *DrawingDoors) File(ctx context.Context, scope domain.DoorScope, f domain.DoorFile) (domain.DoorFileAnswer, error) {
	if f.GitUnclear != nil || f.OverLimit != "" {
		return domain.DoorFileAnswer{Refused: drawingRefuses()}, nil
	}
	decision, err := d.approver.Decide(ctx, fileRequest(scope, f, false))
	if err != nil {
		return domain.DoorFileAnswer{}, fmt.Errorf("deciding on %s's file %s: %w", f.Entry, f.Path, err)
	}
	if !decision.Allowed {
		return domain.DoorFileAnswer{Refused: &domain.DoorError{Code: domain.DoorDenied, Message: refusalText(decision)}}, nil
	}
	return domain.DoorFileAnswer{}, nil
}

func (d *DrawingDoors) Record(_ context.Context, _ domain.DoorScope, use domain.DoorUse) error {
	if domain.DoorRefuses(use.Error) {
		return nil
	}
	switch use.Door {
	case permission.DoorHTTP, permission.DoorNetConnect, permission.DoorNetListen:
		d.networkUses++
	}
	return nil
}
