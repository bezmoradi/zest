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

func WebSwitched(on bool) string {
	if on {
		return "The user turned web access on again before this prompt: you can search the web and read pages."
	}
	return "The user turned web access off before this prompt: you can't search the web or read pages, also when your tool list shows a web tool."
}

const WebStaysOffNotice = "web.enabled is true, but this session started without the web tools and its tool list can't change, so it goes on without them; /new starts a session with them"

const ThinkingDroppedNotice = "the API refused this conversation's earlier thinking, because something sent before it has changed; Zest sends the conversation again without that thinking, and goes on without it: nothing else is lost"
