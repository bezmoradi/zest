package anthropic

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	betaToolChanges = "inline-tools-2026-09-15"

	toolAddition = "tool_addition"
	toolRemoval  = "tool_removal"
)

var fixedToolModels = []string{"claude-mythos-preview", "claude-sonnet-5", "claude-sonnet-4-6", "claude-opus-4-7", "claude-opus-4-6"}

type changedTool struct {
	Type       string `json:"type"`
	Name       string `json:"name,omitzero"`
	Definition any    `json:"definition,omitempty"`
}

type toolChange struct {
	Type string      `json:"type"`
	Tool changedTool `json:"tool"`
}

type recordedChange struct {
	Type string `json:"type"`
	Tool struct {
		Name       string   `json:"name"`
		Definition *apiTool `json:"definition"`
	} `json:"tool"`
}

type toolPlan struct {
	tools    []domain.ToolSpec
	web      bool
	recorded bool
	after    map[int][]toolChange
}

func readToolChanges(v jsontext.Value) []recordedChange {
	if v.Kind() != '[' {
		return nil
	}
	var entries []jsontext.Value
	if err := json.Unmarshal(v, &entries); err != nil {
		return nil
	}
	changes := make([]recordedChange, len(entries))
	for i, entry := range entries {
		if err := json.Unmarshal(entry, &changes[i]); err != nil {
			changes[i] = recordedChange{}
		}
	}
	return changes
}

func recordedChanges(messages []domain.Message) ([]recordedChange, bool) {
	if len(messages) == 0 {
		return nil, false
	}
	for _, b := range slices.Backward(messages[0].Blocks) {
		if c, ok := readCompaction(b); ok && c.summary {
			return c.changes, c.recorded
		}
	}
	return nil, false
}

type toolState struct {
	web     bool
	tools   map[string]apiTool
	unknown bool
}

func definitionOf(t domain.ToolSpec) apiTool {
	return apiTool{Name: t.Name, Description: t.Description, InputSchema: jsontext.Value(t.InputSchema)}
}

func (t apiTool) equal(other apiTool) bool {
	return t.Name == other.Name && t.Description == other.Description && sameJSON(t.InputSchema, other.InputSchema)
}

func sameJSON(a, b jsontext.Value) bool {
	a, b = a.Clone(), b.Clone()
	return a.Canonicalize() == nil && b.Canonicalize() == nil && bytes.Equal(a, b)
}

func (s *toolState) recorded(changes []recordedChange, declared []domain.ToolSpec) {
	for _, c := range changes {
		name := c.Tool.Name
		if c.Tool.Definition != nil {
			name = c.Tool.Definition.Name
		}
		at := slices.IndexFunc(declared, func(t domain.ToolSpec) bool { return t.Name == name })
		switch {
		case slices.Contains(webToolNames(), name):
			s.web = c.Type == toolAddition
		case c.Type == toolRemoval && name != "":
			delete(s.tools, name)
		case c.Type == toolAddition && c.Tool.Definition != nil && name != "":
			s.tools[name] = *c.Tool.Definition
		case c.Type == toolAddition && at >= 0:
			s.tools[name] = definitionOf(declared[at])
		default:
			s.unknown = true
		}
	}
}

func (s *toolState) toolsTo(wanted []domain.ToolSpec) []toolChange {
	var changes []toolChange
	names := make(map[string]bool, len(wanted))
	for _, spec := range wanted {
		names[spec.Name] = true
		want := definitionOf(spec)
		if has, ok := s.tools[spec.Name]; ok && has.equal(want) && !s.unknown {
			continue
		}
		changes = append(changes, toolChange{Type: toolAddition, Tool: changedTool{Type: "tool_definition", Definition: want}})
		s.tools[spec.Name] = want
	}
	for _, name := range slices.Sorted(maps.Keys(s.tools)) {
		if !names[name] {
			changes = append(changes, toolChange{Type: toolRemoval, Tool: changedTool{Type: "tool_reference", Name: name}})
			delete(s.tools, name)
		}
	}
	s.unknown = false
	return changes
}

func (s *toolState) webTo(on, declared bool) []toolChange {
	if on == s.web {
		return nil
	}
	s.web = on
	var changes []toolChange
	if on && !declared {
		for _, definition := range webTools() {
			changes = append(changes, toolChange{Type: toolAddition, Tool: changedTool{Type: "tool_definition", Definition: definition}})
		}
		return changes
	}
	kind := toolRemoval
	if on {
		kind = toolAddition
	}
	for _, name := range webToolNames() {
		changes = append(changes, toolChange{Type: kind, Tool: changedTool{Type: "tool_reference", Name: name}})
	}
	return changes
}

func changeMessage(changes []toolChange) (apiMessage, error) {
	msg := apiMessage{Role: "system"}
	for _, c := range changes {
		block, err := json.Marshal(c)
		if err != nil {
			return msg, fmt.Errorf("encoding the change of the tools: %w", err)
		}
		msg.Content = append(msg.Content, jsontext.Value(block))
	}
	return msg, nil
}

func (p toolPlan) switched() bool {
	return p.recorded || len(p.after) > 0
}

func planTools(req domain.Request, opts bodyOptions) toolPlan {
	messages := withoutAbandonedCalls(view(req.Messages), true)
	changes, recorded := recordedChanges(messages)
	if opts.toolsNow || slices.Contains(fixedToolModels, req.Model) {
		return toolPlan{tools: req.ToolsNow(), web: req.WebNow(), recorded: recorded}
	}
	plan := toolPlan{tools: req.ToolsAtStart(), web: req.WebAtStart(), recorded: recorded, after: map[int][]toolChange{}}
	state := toolState{web: plan.web, tools: make(map[string]apiTool, len(plan.tools))}
	for _, t := range plan.tools {
		state.tools[t.Name] = definitionOf(t)
	}
	state.recorded(changes, plan.tools)
	web, tools := state.web, plan.tools
	answered, marked := false, false
	for i, m := range messages {
		if m.Role == domain.RoleAssistant {
			answered = true
			continue
		}
		if !answered {
			continue
		}
		if m.Web != domain.WebUnchanged {
			web = m.Web == domain.WebTurnedOn
		}
		if !m.Tools.Empty() {
			tools, marked = m.Tools.On(tools), true
		}
		if !endsUserTurn(messages[i+1:]) {
			continue
		}
		steps := state.webTo(web, plan.web)
		if marked {
			steps, marked = append(steps, state.toolsTo(tools)...), false
		}
		if len(steps) > 0 {
			plan.after[i] = steps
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
