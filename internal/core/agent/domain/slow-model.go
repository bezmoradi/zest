package domain

import (
	"fmt"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	readingWorthTelling = 3 * time.Second
	roughDigits         = 100
)

type Reading struct {
	Queued bool
	Tokens int64
	Since  time.Time
}

func (r Reading) Notice(now time.Time) (string, bool) {
	switch {
	case now.Sub(r.Since) < readingWorthTelling:
		return "", false
	case r.Queued:
		return "waiting for the server to finish another answer", true
	case r.Tokens == 0:
		return "", false
	}
	step := int64(1)
	for r.Tokens/step >= roughDigits {
		step *= 10
	}
	tokens := (r.Tokens + step/2) / step * step
	return fmt.Sprintf("waiting for the model to read about %s %s", conversation.GroupDigits(tokens), Plural(int(tokens), "token", "tokens")), true
}

func UnreadTokens(req conversation.Request) int64 {
	if req.Measured.Model == req.Model {
		return EstimateTokens(notFromModel(req.Messages[min(req.Measured.Messages, len(req.Messages)):]))
	}
	texts := []string{req.System}
	for _, t := range req.ToolsNow() {
		texts = append(texts, t.Name, t.Description, string(t.InputSchema))
	}
	return EstimateTextTokens(texts...) + EstimateTokens(req.Messages)
}

func notFromModel(messages []conversation.Message) []conversation.Message {
	var others []conversation.Message
	for _, m := range messages {
		if m.Role != conversation.RoleAssistant {
			others = append(others, m)
		}
	}
	return others
}

func HelpersWaitingNotice(waiting int) string {
	return fmt.Sprintf("%d more explore %s waiting", waiting, Plural(waiting, "helper", "helpers"))
}
