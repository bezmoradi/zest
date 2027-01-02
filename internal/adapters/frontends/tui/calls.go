package tui

import (
	"strings"
	"unicode/utf8"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type openCalls struct {
	edits        map[string]permission.EditChange
	skillReads   map[string]permission.SkillRead
	notesCalls   map[string]int
	toolboxCalls map[string]permission.ToolboxLookup
	blockedCalls map[string]bool
	callLines    map[string]permission.Action
	callCommands map[string]string
	mcpCalls     map[string]permission.MCPCall
	fileReads    map[string]permission.FileRead
	searches     map[string]permission.Action
	explores     map[string]exploreStart
	shellCalls   map[string]permission.Action
	afterHooks   map[string][]func()
}

func newOpenCalls() openCalls {
	return openCalls{
		edits:        map[string]permission.EditChange{},
		skillReads:   map[string]permission.SkillRead{},
		notesCalls:   map[string]int{},
		toolboxCalls: map[string]permission.ToolboxLookup{},
		blockedCalls: map[string]bool{},
		callLines:    map[string]permission.Action{},
		callCommands: map[string]string{},
		mcpCalls:     map[string]permission.MCPCall{},
		fileReads:    map[string]permission.FileRead{},
		searches:     map[string]permission.Action{},
		explores:     map[string]exploreStart{},
		shellCalls:   map[string]permission.Action{},
		afterHooks:   map[string][]func(){},
	}
}

func (m *model) onRequested(callID string, a permission.Action) {
	if shownByResult(a.Kind) {
		m.callLines[callID] = a
	}
	switch a.Kind {
	case permission.ActionEdit:
		m.edits[callID] = a.Edit
		m.commitEdit(a.Edit)
	case permission.ActionSkill:
		m.skillReads[callID] = a.Skill
	case permission.ActionMCP:
		m.commitMCPCall(callID, a.MCP)
	case permission.ActionExtension:
		x := a.Extension
		m.commitMCPCall(callID, permission.MCPCall{Server: "extension " + x.Entry, Tool: x.Tool, Arguments: x.Input})
	case permission.ActionRead:
		m.fileReads[callID] = a.Read
	case permission.ActionSearch:
		m.searches[callID] = a
	case permission.ActionExplore:
		m.commitExploreCall(callID, a)
	case permission.ActionBuild, permission.ActionBuildDiff, permission.ActionBuildReport, permission.ActionBuildMessage:
		m.commitBuildCall(callID, a)
	case permission.ActionShell:
		m.shellCalls[callID] = a
	case permission.ActionNotes:
		m.notesCalls[callID] = utf8.RuneCountInString(a.Notes)
	case permission.ActionToolbox:
		m.toolboxCalls[callID] = a.Toolbox
	case permission.ActionQuestion:
	default:
		if a.Background {
			m.shellCalls[callID] = a
		}
		m.callCommands[callID] = a.Command
		m.commitCommand(a.Command)
	}
}

func shownByResult(kind permission.ActionKind) bool {
	switch kind {
	case permission.ActionRead, permission.ActionSearch, permission.ActionSkill, permission.ActionShell, permission.ActionNotes, permission.ActionToolbox, permission.ActionQuestion:
		return true
	}
	return false
}

func (m *model) showCall(callID string) {
	a, ok := m.callLines[callID]
	if !ok {
		return
	}
	delete(m.callLines, callID)
	m.commitCallLine(a)
}

func (m *model) onRefused(callID string, a permission.Action) {
	switch a.Kind {
	case permission.ActionCommand, permission.ActionEdit, permission.ActionMCP, permission.ActionExtension:
		m.onRequested(callID, a)
	default:
		m.commitCallLine(a)
	}
}

func (m *model) commitCallLine(a permission.Action) {
	m.commitCall(readCall, m.callLabel(a), asCommand)
}

func (m *model) callLabel(a permission.Action) string {
	switch a.Kind {
	case permission.ActionRead:
		return "read " + m.revealLine(a.Read.Shown)
	case permission.ActionSearch:
		return "search " + m.revealLine(a.Search.Describe(a.Read.Shown))
	case permission.ActionSkill:
		return "skill " + strings.TrimSpace(m.revealLine(a.Skill.Name)+" "+m.revealLine(a.Skill.File))
	case permission.ActionShell:
		return a.Tool + " " + m.revealLine(a.Shell.ID)
	case permission.ActionQuestion:
		return "asked you: " + m.revealLine(a.Question)
	case permission.ActionToolbox:
		return m.revealLine(a.Toolbox.Describe())
	}
	return m.revealLine(a.Tool)
}
