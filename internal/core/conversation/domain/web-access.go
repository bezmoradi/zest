package domain

import "slices"

type WebSwitch int

const (
	WebUnchanged WebSwitch = iota
	WebTurnedOff
	WebTurnedOn
)

func SwitchWeb(on bool) WebSwitch {
	if on {
		return WebTurnedOn
	}
	return WebTurnedOff
}

func WebAtStart(messages []Message, declared bool) bool {
	for _, m := range messages {
		if m.Role == RoleAssistant {
			break
		}
		if m.Web != WebUnchanged {
			declared = m.Web == WebTurnedOn
		}
	}
	return declared
}

func WebNow(messages []Message, declared bool) bool {
	for _, m := range slices.Backward(messages) {
		if m.Web != WebUnchanged {
			return m.Web == WebTurnedOn
		}
	}
	return declared
}

func Answered(messages []Message) bool {
	return slices.ContainsFunc(messages, func(m Message) bool { return m.Role == RoleAssistant })
}

func WebCanChange(messages []Message, declared, on bool) bool {
	return !on || WebAtStart(messages, declared) || !Answered(messages)
}
