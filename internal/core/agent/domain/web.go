package domain

import (
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const failedWebCall = "failed"

func WebLine(c conversation.WebCall, reveal func(string) string) string {
	label := "web " + c.Kind.String() + " "
	switch {
	case c.Target != "":
		return label + strings.ReplaceAll(reveal(c.Target), "\n", " ")
	case IsWebSearch(c):
		return label + "(no query given)"
	}
	return label + "(no address given)"
}

func WebOutcome(c conversation.WebCall) string {
	switch {
	case c.Error == failedWebCall:
		return failedWebCall
	case c.Error != "":
		return failedWebCall + ": " + c.Error
	case c.CostMicroUSD > 0:
		return FormatRoundedDollars(c.CostMicroUSD)
	}
	return ""
}

func IsWebSearch(c conversation.WebCall) bool {
	return c.Kind == conversation.WebSearch
}

func WebSwitched(on bool) string {
	if on {
		return "The user turned web access on again before this prompt: you can search the web and read pages."
	}
	return "The user turned web access off before this prompt: you can't search the web or read pages, also when your tool list shows a web tool."
}

const WebStaysOffNotice = "web.enabled is true, but this session started without the web tools and its tool list can't change, so it goes on without them; a new session has them"

const ThinkingDroppedNotice = "the API refused this conversation's earlier thinking, because something sent before it has changed; Zest sends the conversation again without that thinking, and goes on without it: nothing else is lost"
