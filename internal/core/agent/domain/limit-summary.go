package domain

import "fmt"

const LimitSummaryText = "This run has reached a limit, so Zest stops it here and no more tools can run. Reply with a short summary for the user: what is done, what isn't done yet, and what to do next."

func SummarizesAt(end RunEnd) bool {
	if end.Reason != EndLimit {
		return false
	}
	switch end.Limit {
	case LimitTurns, LimitToolCalls, LimitCost:
		return true
	default:
		return false
	}
}

func LimitSummaryNotice(kind LimitKind) string {
	return fmt.Sprintf("the run reached its %s limit; asking the model for a short summary, with no tools", kind)
}

func NoSummaryNotice(why string) string {
	return "no summary: " + why
}
