package domain

import (
	"bytes"
	"slices"
)

type ToolChanges struct {
	Added   []ToolSpec
	Removed []string
}

func (c ToolChanges) Empty() bool {
	return len(c.Added) == 0 && len(c.Removed) == 0
}

func (c ToolChanges) On(tools []ToolSpec) []ToolSpec {
	if c.Empty() {
		return tools
	}
	now := slices.DeleteFunc(slices.Clone(tools), func(t ToolSpec) bool { return slices.Contains(c.Removed, t.Name) })
	for _, added := range c.Added {
		if i := toolAt(now, added.Name); i >= 0 {
			now[i] = added
		} else {
			now = append(now, added)
		}
	}
	return now
}

func (c ToolChanges) Then(next ToolChanges) ToolChanges {
	if next.Empty() {
		return c
	}
	gone := slices.DeleteFunc(slices.Concat(c.Removed, next.Removed), func(name string) bool { return toolAt(next.Added, name) >= 0 })
	slices.Sort(gone)
	return ToolChanges{Added: next.On(c.Added), Removed: slices.Compact(gone)}
}

func (c ToolChanges) And(other ToolChanges) ToolChanges {
	for _, t := range other.Added {
		if toolAt(c.Added, t.Name) < 0 {
			c.Added = append(c.Added, t)
		}
	}
	for _, name := range other.Removed {
		if !slices.Contains(c.Removed, name) {
			c.Removed = append(c.Removed, name)
		}
	}
	return c
}

func ToolsChanged(before, now []ToolSpec) ToolChanges {
	var c ToolChanges
	for _, t := range now {
		if i := toolAt(before, t.Name); i < 0 || !before[i].same(t) {
			c.Added = append(c.Added, t)
		}
	}
	for _, t := range before {
		if toolAt(now, t.Name) < 0 {
			c.Removed = append(c.Removed, t.Name)
		}
	}
	return c
}

func ToolsAtStart(messages []Message, declared []ToolSpec) []ToolSpec {
	for _, m := range messages {
		if m.Role == RoleAssistant {
			break
		}
		declared = m.Tools.On(declared)
	}
	return declared
}

func ToolsNow(messages []Message, declared []ToolSpec) []ToolSpec {
	for _, m := range messages {
		declared = m.Tools.On(declared)
	}
	return declared
}

func (t ToolSpec) SameDefinition(other ToolSpec) bool {
	return t.Description == other.Description && bytes.Equal(t.InputSchema, other.InputSchema)
}

func (t ToolSpec) same(other ToolSpec) bool {
	return t.SameDefinition(other) && t.Native == other.Native && t.Runs == other.Runs && slices.Equal(t.Servers, other.Servers)
}

func toolAt(tools []ToolSpec, name string) int {
	return slices.IndexFunc(tools, func(t ToolSpec) bool { return t.Name == name })
}
