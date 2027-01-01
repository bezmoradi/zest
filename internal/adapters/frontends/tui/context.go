package tui

import (
	"fmt"
	"unicode/utf8"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const charsPerToken = 4

type contextEstimate struct {
	system, tools, agentsMD, skillsList, loadedSkills, messages, other int64
}

func estimateTokens(text string) int64 {
	return int64((utf8.RuneCountInString(text) + charsPerToken - 1) / charsPerToken)
}

func estimateContext(snap agentdomain.ContextSnapshot) contextEstimate {
	var e contextEstimate
	e.system = estimateTokens(snap.System)
	for _, t := range snap.Tools {
		e.tools += estimateTokens(t.Name + t.Description + string(t.InputSchema))
	}
	e.agentsMD, e.skillsList = estimateTokens(snap.Instructions), estimateTokens(snap.Skills)
	var all int64
	for _, msg := range snap.Messages {
		for _, b := range msg.Blocks {
			text := blockText(b)
			if b.Kind == conversation.BlockText && msg.Role == conversation.RoleUser {
				var agentsMD, skillsList string
				agentsMD, skillsList, text = instructions.SplitBlocks(text)
				e.agentsMD += estimateTokens(agentsMD)
				e.skillsList += estimateTokens(skillsList)
			}
			all += estimateTokens(text)
			if instructions.IsSkillText(text) {
				e.loadedSkills += estimateTokens(text)
			}
		}
	}
	e.messages = all - e.loadedSkills
	if snap.Used > 0 {
		e.other = snap.Used - e.total()
		if e.other < 0 {
			e.messages, e.other = max(e.messages+e.other, 0), 0
		}
	}
	return e
}

func blockText(b conversation.Block) string {
	switch b.Kind {
	case conversation.BlockText:
		return b.Text
	case conversation.BlockToolCall:
		return b.ToolCall.Name + string(b.ToolCall.Input)
	case conversation.BlockToolResult:
		return b.ToolResult.Content
	}
	return ""
}

func (e contextEstimate) total() int64 {
	return e.system + e.tools + e.agentsMD + e.skillsList + e.loadedSkills + e.messages + e.other
}

func percent(used, window int64) string {
	p := used * 100 / window
	if p == 0 && used > 0 {
		return "<1%"
	}
	return fmt.Sprintf("%d%%", p)
}

func (m *model) contextCommand(args []string) {
	if len(args) > 0 {
		m.commitError("usage: `/context`, with no arguments")
		return
	}
	snap := m.session.Context.Context()
	e := estimateContext(snap)
	measured := snap.Used > 0
	used, approx, how := snap.Used, "", "Measured from the last response"
	switch {
	case !measured && snap.Compacted:
		used, approx, how = e.total(), "~", "Estimated: no response since the conversation was compacted, so its summary isn't counted yet"
	case !measured:
		used, approx, how = e.total(), "~", "Estimated: no response yet in this conversation"
	}
	rows := map[string]screen.Record{screen.ContextUsed: valueRow("Used", approx+conversation.GroupDigits(used)+" tokens")}
	if snap.Window > 0 {
		rows[screen.ContextUsed] = valueRow("Used", fmt.Sprintf("%s%s of %s tokens (%s)", approx, conversation.GroupDigits(used), conversation.GroupDigits(snap.Window), percent(used, snap.Window)))
		rows[screen.ContextFree] = valueRow("Free", approx+conversation.GroupDigits(max(snap.Window-used, 0))+" tokens")
	} else {
		how += "; Zest doesn't know the context window of " + m.reveal(snap.Model)
	}
	part := func(name, label string, tokens int64) {
		rows[name] = screen.Record{Name: label, Text: []screen.Value{number(conversation.GroupDigits(tokens))}}
	}
	part(screen.ContextSystemPrompt, "System prompt", e.system)
	part(screen.ContextToolDefinitions, "Tool definitions", e.tools)
	part(screen.ContextSkillsList, "Skills list", e.skillsList)
	part(screen.ContextInstructions, "Instructions", e.agentsMD)
	part(screen.ContextLoadedSkills, "Loaded skills", e.loadedSkills)
	part(screen.ContextMessages, "Messages", e.messages)
	if measured {
		part(screen.ContextOther, "Other", e.other)
	}
	how += fmt.Sprintf("; parts are estimated at about %d characters a token", charsPerToken)
	if measured && !m.layout.Hides(screen.ContextReport+"."+screen.ContextOther, false) {
		how += ", and Other is what the total leaves"
	}
	reports := []screen.Report{{Groups: m.groupsOf(screen.ContextReport, rows), Closing: how}}
	if files := m.instructionRows(snap.InstructionFiles); len(files) > 0 {
		reports = append(reports, screen.Report{Title: "Instruction files sent", Groups: []screen.ReportGroup{{Records: files}}})
	}
	m.showReport(reports...)
}

func (m *model) instructionRows(files []agentdomain.InstructionFile) []screen.Record {
	rows := make([]screen.Record, 0, len(files))
	for _, f := range files {
		rows = append(rows, screen.Record{Name: conversation.GroupDigits(int64(f.Bytes)) + " bytes", Text: []screen.Value{exactly(screen.Plain, shortPath(m.revealLine(f.Path), m.home))}})
	}
	return rows
}
