package services

import (
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (rn *run) repeatStop(call conversation.ToolCall) *halt {
	if rn.repeats == nil || !rn.repeats.Stops(call.Name, call.Input) {
		return nil
	}
	end := domain.RunEnd{Reason: domain.EndLimit, Limit: domain.LimitRepeats, Message: domain.DescribeRepeat(call.Name)}
	rn.trace("repeat_stop", "call_id", call.ID, "tool", call.Name, "reason", end.Message)
	return &halt{end: end, rest: domain.NotRunLimit}
}

func (rn *run) noteRepeat(call conversation.ToolCall, out domain.Outcome) {
	if rn.repeats != nil {
		rn.repeats.Record(call.Name, call.Input, out)
	}
}
