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
	var gone, rebuilt []string
	for _, old := range started {
		at := slices.IndexFunc(now, func(t conversation.ToolSpec) bool { return t.Name == old.Name })
		if at < 0 {
			gone = append(gone, old.Name)
			continue
		}
		if old.Build != "" && now[at].Build != "" && old.Build != now[at].Build {
			rebuilt = append(rebuilt, old.Name)
		}
		if !commandChanged(old, now[at]) {
			continue
		}
		changed = append(changed, old.Name)
		notices = append(notices, permission.ToolChanged(old.Name)+"; the model still has its old description, so its next call asks you, also under autopilot")
	}
	if len(rebuilt) > 0 {
		notices = append(notices, rebuiltNotice(rebuilt))
	}
	if len(gone) > 0 {
		notices = append(notices, goneNotice(gone))
	}
	return changed, notices
}

func commandChanged(old, now conversation.ToolSpec) bool {
	if old.Runs == "" && now.Runs == "" {
		return false
	}
	sameCommand := old.Runs == "" || old.Runs == now.Runs
	return !sameCommand || !strings.HasPrefix(old.Description, now.Opening) || !bytes.Equal(old.InputSchema, now.InputSchema)
}

func namedTools(names []string) string {
	named := strings.Join(names[:min(len(names), maxNamedTools)], ", ")
	if more := len(names) - maxNamedTools; more > 0 {
		named += fmt.Sprintf(" and %d more", more)
	}
	return named
}

func rebuiltNotice(rebuilt []string) string {
	if len(rebuilt) == 1 {
		return "an extension's tool has a new build since this session started: " + rebuilt[0] + ". The model still has its old description; a new session gives it the new one"
	}
	return fmt.Sprintf("%d tools of extensions have a new build since this session started: %s. The model still has their old descriptions; a new session gives it the new ones", len(rebuilt), namedTools(rebuilt))
}

func goneNotice(gone []string) string {
	named := namedTools(gone)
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
