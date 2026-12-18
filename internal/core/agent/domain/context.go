package domain

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

type ContextFill struct {
	Used   int64
	Window int64
}

type ContextSnapshot struct {
	ContextFill
	Model            string
	System           string
	Tools            []conversation.ToolSpec
	Instructions     string
	InstructionFiles []InstructionFile
	Skills           string
	Messages         []conversation.Message
	Compacted        bool
}
