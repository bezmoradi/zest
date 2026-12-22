package services

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"sync"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const maxNamedTools = 10

func toolsSince(started, now []conversation.ToolSpec) (changed, notices []string) {
	var gone []string
	for _, old := range started {
		at := slices.IndexFunc(now, func(t conversation.ToolSpec) bool { return t.Name == old.Name })
		if at < 0 {
			gone = append(gone, old.Name)
			continue
		}
		if old.Runs == "" && now[at].Runs == "" || sameTool(old, now[at]) {
			continue
		}
		changed = append(changed, old.Name)
		notices = append(notices, permission.ToolChanged(old.Name)+"; the model still has its old description, so its next call asks you, also under autopilot")
	}
	if len(gone) > 0 {
		notices = append(notices, goneNotice(gone))
	}
	return changed, notices
}

func sameTool(a, b conversation.ToolSpec) bool {
	return a.Runs == b.Runs && a.Description == b.Description && bytes.Equal(a.InputSchema, b.InputSchema)
}

func goneNotice(gone []string) string {
	named := strings.Join(gone[:min(len(gone), maxNamedTools)], ", ")
	if more := len(gone) - maxNamedTools; more > 0 {
		named += fmt.Sprintf(" and %d more", more)
	}
	if len(gone) == 1 {
		return "a tool this session started with is gone: " + named + ". The model still knows it, and a call to it is refused; a new session offers only the tools there are now"
	}
	return fmt.Sprintf("%d tools this session started with are gone: %s. The model still knows them, and a call to one is refused; a new session offers only the tools there are now", len(gone), named)
}

type changedTools struct {
	mu    sync.Mutex
	names []string
}

func newChangedTools(names []string) *changedTools {
	return &changedTools{names: slices.Clone(names)}
}

func (c *changedTools) has(tool string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Contains(c.names, tool)
}

func (c *changedTools) reviewed(tool string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.names = slices.DeleteFunc(c.names, func(t string) bool { return t == tool })
}
