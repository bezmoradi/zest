package tui

import (
	"fmt"
	"unicode/utf8"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
)

const (
	charsPerToken    = 4
	contextShownFrom = 50
	contextWarnFrom  = 80
)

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

func (m *model) contextStatus() (string, bool) {
	if m.session.Context == nil {
		return "", false
	}
	fill := m.session.Context.ContextFill()
	if fill.Used == 0 || fill.Window == 0 {
		return "", false
	}
	p := fill.Used * 100 / fill.Window
	usage := m.cfg.Display.ContextUsage
	if usage == ContextUsageOff || (usage != ContextUsageAlways && p < contextShownFrom) {
		return "", false
	}
	return fmt.Sprintf("%d%% context", p), p >= contextWarnFrom
}

func (m *model) contextCommand(args []string) {
	if len(args) > 0 {
		m.commitUsage("usage: /context, with no arguments")
		return
	}
	snap, err := m.session.Context.Context()
	if err != nil {
		m.commitError("couldn't measure the context: " + m.sanitize(err.Error()))
		return
	}
	e := estimateContext(snap)
	measured := snap.Used > 0
	used, approx, how := snap.Used, "", "Measured from the last response"
	switch {
	case !measured && snap.Compacted:
		used, approx, how = e.total(), "~", "Estimated: no response since the conversation was compacted, so its summary isn't counted yet"
	case !measured:
		used, approx, how = e.total(), "~", "Estimated: no response yet in this conversation"
	}
	row := func(label, value string) reportRow {
		return reportRow{cols: []span{{label, m.th.muted}}, value: []span{{value, m.th.plain}}}
	}
	total := []reportRow{row("Used", approx+conversation.GroupDigits(used)+" tokens")}
	if snap.Window > 0 {
		total = []reportRow{
			row("Used", fmt.Sprintf("%s%s of %s tokens (%s)", approx, conversation.GroupDigits(used), conversation.GroupDigits(snap.Window), percent(used, snap.Window))),
			row("Free", approx+conversation.GroupDigits(max(snap.Window-used, 0))+" tokens"),
		}
	} else {
		how += "; Zest doesn't know the context window of " + m.reveal(snap.Model)
	}
	part := func(label string, tokens int64) reportRow {
		r := row(label, conversation.GroupDigits(tokens))
		r.right = true
		return r
	}
	parts := []reportRow{
		part("System prompt", e.system),
		part("Tool definitions", e.tools),
		part("Skills list", e.skillsList),
		part("Instructions", e.agentsMD),
		part("Loaded skills", e.loadedSkills),
		part("Messages", e.messages),
	}
	if measured {
		parts = append(parts, part("Other", e.other))
	}
	how += fmt.Sprintf("; parts are estimated at about %d characters a token", charsPerToken)
	if measured {
		how += ", and Other is what the total leaves"
	}
	reports := []report{{heading: "Context", groups: [][]reportRow{total, parts}, closing: how}}
	if files := m.instructionRows(snap.InstructionFiles); len(files) > 0 {
		reports = append(reports, report{heading: "Instruction files sent", groups: [][]reportRow{files}})
	}
	m.commitReport(reports...)
}

func (m *model) instructionRows(files []agentdomain.InstructionFile) []reportRow {
	rows := make([]reportRow, 0, len(files))
	for _, f := range files {
		rows = append(rows, reportRow{
			cols:  []span{{conversation.GroupDigits(int64(f.Bytes)) + " bytes", m.th.muted}},
			value: []span{{shortPath(m.revealLine(f.Path), m.home), m.th.plain}},
		})
	}
	return rows
}
