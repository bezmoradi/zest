package domain

import (
	"fmt"
	"slices"
)

func EffortProblem(model, level string, levels []string) string {
	if level == "" || slices.Contains(levels, level) {
		return ""
	}
	return fmt.Sprintf("%s has no effort level %s; it takes %s", model, level, JoinOr(levels))
}
