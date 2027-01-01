package services

import (
	"bytes"
	"slices"
	"strings"
	"sync"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type ChangedTool struct {
	Name   string
	Change permission.ToolChange
}

func changedSince(vetted map[string]session.VettedTool, now []conversation.ToolSpec) []ChangedTool {
	var changed []ChangedTool
	for _, t := range now {
		old, known := vetted[t.Name]
		switch {
		case !known || !commandChanged(old.Spec, t):
		case old.Ran:
			changed = append(changed, ChangedTool{Name: t.Name, Change: permission.ToolChangedSinceRun})
		default:
			changed = append(changed, ChangedTool{Name: t.Name, Change: permission.ToolChangedSinceFirst})
		}
	}
	return changed
}

func commandChanged(old, now conversation.ToolSpec) bool {
	if old.Runs == "" && now.Runs == "" {
		return false
	}
	return old.Runs != now.Runs || !strings.HasPrefix(old.Description, now.Opening) || !bytes.Equal(old.InputSchema, now.InputSchema)
}

type changedTools struct {
	mu    sync.Mutex
	tools []ChangedTool
}

func newChangedTools(tools []ChangedTool) *changedTools {
	return &changedTools{tools: slices.Clone(tools)}
}

func (c *changedTools) change(tool string) permission.ToolChange {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.tools {
		if t.Name == tool {
			return t.Change
		}
	}
	return permission.ToolUnchanged
}

func (c *changedTools) reviewed(tool string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tools = slices.DeleteFunc(c.tools, func(t ChangedTool) bool { return t.Name == tool })
}
