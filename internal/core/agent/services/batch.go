package services

import (
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const batchLookahead = 9

func (rn *run) lookahead(later []conversation.ToolCall, mode permission.EditMode) []permission.ApprovalRequest {
	var out []permission.ApprovalRequest
	for _, call := range later {
		if len(out) == batchLookahead || rn.ctx.Err() != nil {
			break
		}
		tool, ok := rn.deps.Tools.Lookup(call.Name)
		if !ok {
			continue
		}
		prepared, err := tool.Prepare(rn.ctx, call.ID, call.Input)
		if err != nil {
			continue
		}
		out = append(out, permission.ApprovalRequest{
			CallID:               call.ID,
			Action:               prepared.Action,
			SessionRoot:          rn.cfg.SessionRoot,
			OutcomeUnknownRepeat: rn.repeatsUnknown(prepared.Action),
			EditMode:             mode,
		})
	}
	return out
}
