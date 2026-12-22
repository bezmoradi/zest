package anthropic

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	betaToolChanges = "inline-tools-2026-09-15"

	toolAddition = "tool_addition"
	toolRemoval  = "tool_removal"
)

var fixedToolModels = []string{"claude-mythos-preview", "claude-sonnet-5", "claude-sonnet-4-6", "claude-opus-4-7", "claude-opus-4-6"}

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
	recorded bool
	after    map[int]bool
}

func readToolChanges(v jsontext.Value) []toolChange {
	if v.Kind() != '[' {
		return nil
	}
	var entries []jsontext.Value
	if err := json.Unmarshal(v, &entries); err != nil {
		return nil
	}
	changes := make([]toolChange, len(entries))
	for i, entry := range entries {
		if err := json.Unmarshal(entry, &changes[i]); err != nil {
			changes[i] = toolChange{}
		}
	}
	return changes
}

func recordedChanges(messages []domain.Message) []toolChange {
	if len(messages) == 0 {
		return nil
	}
	for _, b := range slices.Backward(messages[0].Blocks) {
		if c, ok := readCompaction(b); ok && c.summary {
			return c.changes
		}
	}
	return nil
}

func webAfter(changes []toolChange) bool {
	on := true
	for _, c := range changes {
		if slices.Contains(webToolNames(), c.Tool.Name) {
			on = c.Type == toolAddition
		}
	}
	return on
}

func planWeb(req domain.Request) webPlan {
	messages := view(req.Messages)
	changes := recordedChanges(messages)
	recorded := len(changes) > 0
	if slices.Contains(fixedToolModels, req.Model) {
		if recorded {
			return webPlan{declared: req.WebAtStart(), recorded: true}
		}
		return webPlan{declared: req.WebNow()}
	}
	plan := webPlan{declared: req.WebAtStart(), recorded: recorded, after: map[int]bool{}}
	if !plan.declared {
		return plan
	}
	on, answered := webAfter(changes), false
	wanted := on
	for i, m := range messages {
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
	kind := toolRemoval
	if on {
		kind = toolAddition
	}
	msg := apiMessage{Role: "system"}
	for _, name := range webToolNames() {
		block, err := json.Marshal(toolChange{Type: kind, Tool: toolReference{Type: "tool_reference", Name: name}})
		if err != nil {
			return msg, fmt.Errorf("encoding the change of the web tools: %w", err)
		}
		msg.Content = append(msg.Content, jsontext.Value(block))
	}
	return msg, nil
}

func toolSwitchOf(req domain.Request) domain.ToolSwitch {
	plan := planWeb(req)
	switch {
	case plan.recorded:
		return domain.ToolsSwitchCompacted
	case len(plan.after) > 0:
		return domain.ToolsSwitched
	}
	return domain.ToolsUnswitched
}
