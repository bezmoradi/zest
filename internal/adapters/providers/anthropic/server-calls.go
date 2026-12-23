package anthropic

import (
	"encoding/json/v2"
	"slices"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type serverBlock struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	ToolUseID string `json:"tool_use_id"`
}

func readServerBlock(b domain.Block) serverBlock {
	var head serverBlock
	if b.Kind != domain.BlockOpaque || json.Unmarshal(b.Provider.Raw, &head) != nil {
		return serverBlock{}
	}
	return head
}

func (*Adapter) AwaitsServerTool(messages []domain.Message) bool {
	last := resumedTurn(messages)
	return last >= 0 && len(unansweredCalls(messages[last:])) > 0
}

func resumedTurn(messages []domain.Message) int {
	for i, m := range slices.Backward(messages) {
		if m.Role == domain.RoleAssistant {
			return i
		}
		if slices.ContainsFunc(m.Blocks, func(b domain.Block) bool { return b.Kind != domain.BlockToolResult }) {
			return -1
		}
	}
	return -1
}

func unansweredCalls(messages []domain.Message) map[string]domain.Block {
	calls := map[string]domain.Block{}
	for _, m := range messages {
		if m.Role != domain.RoleAssistant {
			continue
		}
		for _, b := range m.Blocks {
			switch head := readServerBlock(b); {
			case head.Type == serverToolUseBlock:
				calls[head.ID] = b
			case webResultKinds[head.Type] != 0:
				delete(calls, head.ToolUseID)
			}
		}
	}
	return calls
}

func withoutAbandonedCalls(messages []domain.Message, resumes bool) []domain.Message {
	abandoned := unansweredCalls(messages)
	if last := resumedTurn(messages); resumes && last >= 0 {
		for id := range unansweredCalls(messages[last:]) {
			delete(abandoned, id)
		}
	}
	if len(abandoned) == 0 {
		return messages
	}
	kept := slices.Clone(messages)
	for i := range kept {
		kept[i].Blocks = slices.DeleteFunc(slices.Clone(kept[i].Blocks), func(b domain.Block) bool {
			head := readServerBlock(b)
			_, gone := abandoned[head.ID]
			return gone && head.Type == serverToolUseBlock
		})
	}
	return kept
}
