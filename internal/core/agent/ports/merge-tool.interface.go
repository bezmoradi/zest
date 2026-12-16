package ports

import (
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type MergeTool interface {
	Spec() conversation.ToolSpec
	Decode(input []byte) (domain.MergedFindings, error)
}
