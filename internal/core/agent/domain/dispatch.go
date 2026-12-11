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
	found := 0
	for _, call := range m.ToolCalls() {
		if call.ID == id {
			found++
		}
	}
	return found == 1
}

func RepeatedCallID(m conversation.Message) (string, bool) {
	seen := map[string]bool{}
	for _, call := range m.ToolCalls() {
		if seen[call.ID] {
			return call.ID, true
		}
		seen[call.ID] = true
	}
	return "", false
}
