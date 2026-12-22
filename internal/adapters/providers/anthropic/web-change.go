package anthropic

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const betaToolChanges = "mid-conversation-tool-changes-2026-07-01"

var fixedToolModels = []string{"claude-sonnet-5", "claude-3-", "claude-haiku-4-", "claude-sonnet-4-", "claude-opus-4", "claude-opus-4-0", "claude-opus-4-1", "claude-opus-4-5", "claude-opus-4-6", "claude-opus-4-7"}

type toolReference struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type toolChange struct {
	Type string        `json:"type"`
	Tool toolReference `json:"tool"`
}

type webPlan struct {
	declared bool
	after    map[int]bool
}

func changesTools(model string) bool {
	return !slices.ContainsFunc(fixedToolModels, func(m string) bool {
		return model == m || strings.HasSuffix(m, "-") && strings.HasPrefix(model, m) || strings.HasPrefix(model, m+"-20")
	})
}

func planWeb(req domain.Request) webPlan {
	if !changesTools(req.Model) {
		return webPlan{declared: req.WebNow()}
	}
	plan := webPlan{declared: req.WebAtStart(), after: map[int]bool{}}
	if !plan.declared {
		return plan
	}
	messages := view(req.Messages)
	on, wanted, answered := true, true, false
	for i, m := range messages {
		if len(sendable(m).Blocks) == 0 {
			continue
		}
		if m.Role == domain.RoleAssistant {
			answered = true
			continue
		}
		if answered && m.Web != domain.WebUnchanged {
			wanted = m.Web == domain.WebTurnedOn
		}
		if wanted != on && endsUserTurn(messages[i+1:]) {
			plan.after[i], on = wanted, wanted
		}
	}
	return plan
}

func endsUserTurn(rest []domain.Message) bool {
	for _, m := range rest {
		if len(sendable(m).Blocks) > 0 {
			return m.Role == domain.RoleAssistant
		}
	}
	return true
}

func webChange(on bool) (apiMessage, error) {
	kind := "tool_removal"
	if on {
		kind = "tool_addition"
	}
	msg := apiMessage{Role: "system"}
	for _, name := range []string{webSearchName, webFetchName} {
		block, err := json.Marshal(toolChange{Type: kind, Tool: toolReference{Type: "tool_reference", Name: name}})
		if err != nil {
			return msg, fmt.Errorf("encoding the change of the web tools: %w", err)
		}
		msg.Content = append(msg.Content, jsontext.Value(block))
	}
	return msg, nil
}

func withToolChanges(betas string, req domain.Request) string {
	if len(planWeb(req).after) == 0 {
		return betas
	}
	return betas + "," + betaToolChanges
}
