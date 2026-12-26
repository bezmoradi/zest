package domain

import (
	"fmt"
	"slices"
)

const EffortDefault = "default"

type Effort struct {
	Start string
	Top   string
}

func (e Effort) After(messages []Message, sameModel bool) Effort {
	start := EffortAtStart(messages, e.Start)
	if sameModel {
		return Effort{Start: start, Top: e.Top}
	}
	return Effort{Start: start, Top: EffortNow(messages, start)}
}

func EffortAtStart(messages []Message, atStart string) string {
	for _, m := range messages {
		if m.Role == RoleAssistant {
			break
		}
		if m.Effort != "" {
			atStart = m.Effort
		}
	}
	return atStart
}

func EffortNow(messages []Message, atStart string) string {
	for _, m := range slices.Backward(messages) {
		if m.Effort != "" {
			return m.Effort
		}
	}
	return atStart
}

func EffortJustChanged(messages []Message) bool {
	for i, m := range slices.Backward(messages) {
		if m.Role == RoleAssistant {
			return false
		}
		if m.Effort != "" {
			return Answered(messages[:i])
		}
	}
	return false
}

func NamedEffort(level, modelDefault string) string {
	if level == EffortDefault {
		return modelDefault
	}
	return level
}

func EffortChanges(messages []Message, modelDefault string) map[int]string {
	changes, answered := map[int]string{}, false
	for i, m := range messages {
		answered = answered || m.Role == RoleAssistant
		if answered && m.Effort != "" {
			changes[i] = NamedEffort(m.Effort, modelDefault)
		}
	}
	return changes
}

func EffortProblem(model, level string, levels []string) string {
	if level == "" || slices.Contains(levels, level) {
		return ""
	}
	if len(levels) == 0 {
		return fmt.Sprintf("%s has no effort levels, so it can't take %s", model, level)
	}
	return fmt.Sprintf("%s has no effort level %s; it takes %s", model, level, JoinOr(levels))
}
