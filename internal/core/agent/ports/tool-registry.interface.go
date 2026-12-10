package ports

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

type ToolRegistry interface {
	Register(t Tool) error
	Lookup(name string) (Tool, bool)
	Specs() []conversation.ToolSpec
}
