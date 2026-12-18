package domain

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

func WebLabel(c conversation.WebCall) string {
	return "web " + c.Kind.String()
}

func WebOutcome(c conversation.WebCall) string {
	switch {
	case c.Error != "":
		return "failed: " + c.Error
	case c.CostMicroUSD > 0:
		return FormatMicroUSD(c.CostMicroUSD)
	}
	return ""
}

func IsWebSearch(c conversation.WebCall) bool {
	return c.Kind == conversation.WebSearch
}
