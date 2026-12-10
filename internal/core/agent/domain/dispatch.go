package domain

import (
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type DispatchCheck struct {
	Response   conversation.Response
	CallID     string
	Registered bool
	Prepared   bool
	Decision   permission.Decision
}

func MayDispatch(c DispatchCheck) bool {
	return c.Response.Stop.Kind == conversation.StopToolUse &&
		hasCall(c.Response.Message, c.CallID) &&
		c.Registered &&
		c.Prepared &&
		c.Decision.Allowed
}

func hasCall(m conversation.Message, id string) bool {
	if id == "" {
		return false
	}
	for _, call := range m.ToolCalls() {
		if call.ID == id {
			return true
		}
	}
	return false
}
