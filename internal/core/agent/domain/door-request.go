package domain

import (
	"fmt"
	"slices"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const DrawingRefuses = "what an extension draws on the screen runs on its own, so it can't run commands, write files, use the model or show a line"

type DoorRequest struct {
	extension  ActiveExtension
	scope      DoorScope
	operations int
	sockets    int
	modelCalls int
}

type DoorRefusal struct {
	Problem    DoorError
	Unrecorded bool
}

func NewDoorRequest(extension ActiveExtension, scope DoorScope) *DoorRequest {
	return &DoorRequest{extension: extension, scope: scope}
}

func (r *DoorRequest) Operations() int { return r.operations }

func (r *DoorRequest) OverLimit() string {
	if r.operations < MaxDoorOperations {
		return ""
	}
	return fmt.Sprintf("this request already made %d recorded operations", MaxDoorOperations)
}

func (r *DoorRequest) Count() { r.operations++ }

func (r *DoorRequest) Operation() *DoorRefusal {
	over := r.OverLimit()
	r.Count()
	if over != "" {
		return &DoorRefusal{Problem: DoorError{Code: DoorLimit, Message: over}, Unrecorded: true}
	}
	return nil
}

func (r *DoorRequest) Refuse(problem DoorError) *DoorRefusal {
	if over := r.Operation(); over != nil {
		return over
	}
	return &DoorRefusal{Problem: problem}
}

func (r *DoorRequest) Closed(door permission.DoorKind) *DoorRefusal {
	if !r.scope.Closes(door) {
		return nil
	}
	if DrawsOnScreen(r.scope.Kind) && !slices.Contains(networkDoors, door) {
		return r.Refuse(DoorError{Code: DoorDenied, Message: DrawingRefuses})
	}
	return r.Refuse(DoorError{Code: DoorReadOnly, Message: "the door is closed in this conversation"})
}

func DoorRefuses(code string) bool {
	switch code {
	case DoorDenied, DoorReadOnly, DoorBadRequest, DoorLimit, DoorTooLarge, DoorNotInDescribe:
		return true
	}
	return false
}

func (r *DoorRequest) Settle(before int, problem *DoorError) *DoorRefusal {
	if problem == nil || !DoorRefuses(problem.Code) || r.operations != before {
		return nil
	}
	return r.Refuse(*problem)
}
