package domain

import (
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type PreparedCall struct {
	CallID string
	Tool   string
	Action permission.Action
}

type ExecHooks struct {
	Launched func(execution.Launch) error
}
