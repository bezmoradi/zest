package tui

import (
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	glyphBuild     = "⚒"
	glyphBuildDiff = "±"
)

func (m *model) commitBuildCall(callID string, a permission.Action) {
	m.explores[callID] = exploreStart{at: time.Now(), cost: m.usage.CostMicroUSD, build: a.Kind == permission.ActionBuild}
	glyph, text := glyphBuild+" ", "build "+m.reveal(strings.TrimSpace(a.Task))
	if a.Kind == permission.ActionBuildDiff {
		glyph, text = glyphBuildDiff+" ", strings.TrimSpace("build_diff "+m.reveal(a.DiffPath))
	}
	first, _, more := strings.Cut(text, "\n")
	if more {
		first += " …"
	}
	m.commitWrapped(span{glyph, m.th.command.Bold(true)}, first, m.th.command)
}

func (m *model) builderEvent(ev agentdomain.Event) bool {
	return ev.ParentCallID != "" && ev.Kind == agentdomain.EventAssistantText
}
