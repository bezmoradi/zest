package domain

import (
	"context"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type PreparedCall struct {
	CallID    string
	Tool      string
	Action    permission.Action
	Edit      execution.EditPlan
	Args      []string
	HardenGit bool
}

type EditHashes struct {
	Before string
	After  string
}

type ExecHooks struct {
	Launched   func(execution.Launch) error
	Writing    func(EditHashes) error
	SaveOutput func([]byte)
	Explore    func(ctx context.Context, callID string, action permission.Action) ExploreResult
	Build      func(ctx context.Context, callID string, action permission.Action) BuildResult
	Correct    func(text string) string
	BuildDiff  func(ctx context.Context, path string) (string, error)
	AskUser    func(ctx context.Context, callID string, action permission.Action) (Outcome, error)
	Report     func(report permission.BuildReport) (text string, sentBack bool)
	Ended      func()
	Steered    <-chan struct{}
	Capture    int
	Scope      DoorScope
	Doors      DoorHooks
}

type DoorHooks struct {
	Exec   func(ctx context.Context, scope DoorScope, x DoorExec) (DoorExecResult, error)
	File   func(ctx context.Context, scope DoorScope, f DoorFile) (DoorFileAnswer, error)
	Model  func(ctx context.Context, scope DoorScope, m DoorModel) (DoorModelResult, error)
	Ask    func(ctx context.Context, scope DoorScope, q UserQuestion) (DoorAnswer, error)
	Record func(ctx context.Context, scope DoorScope, use DoorUse) error
}

type RejectedError struct {
	Text    string
	Reason  string
	Action  permission.Action
	Lasting bool
}

func (e *RejectedError) Error() string {
	return e.Text
}
