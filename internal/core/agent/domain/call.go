package domain

import (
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
}

type RejectedError struct {
	Text string
}

func (e *RejectedError) Error() string {
	return e.Text
}
