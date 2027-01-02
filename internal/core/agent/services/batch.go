package services

import (
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const batchLookahead = 9

func (rn *run) lookahead(later []conversation.ToolCall, autopilot bool) []permission.ApprovalRequest {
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
		if prepared.Action.Kind == permission.ActionQuestion {
			break
		}
		out = append(out, permission.ApprovalRequest{
			CallID:               call.ID,
			Reply:                rn.reply,
			Action:               prepared.Action,
			SessionRoot:          rn.cfg.SessionRoot,
			OutcomeUnknownRepeat: rn.repeatsUnknown(prepared.Action),
			ToolChange:           rn.changedTools.change(prepared.Tool),
			Autopilot:            autopilot,
		})
	}
	return out
}
