package ports

import "github.com/bezmoradi/zest/internal/core/agent/domain"

type ContextView interface {
	ContextFill() domain.ContextFill
	Context() domain.ContextSnapshot
	InstructionFiles() []domain.InstructionFile
}
