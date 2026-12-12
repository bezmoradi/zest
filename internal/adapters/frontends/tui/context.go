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
	contextLabelSize = 18
	contextShownFrom = 50
	contextWarnFrom  = 80
)

type contextEstimate struct {
	system, tools, agentsMD, skillsList, loadedSkills, messages int64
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
		e.messages = max(snap.Used-e.system-e.tools-e.agentsMD-e.skillsList-e.loadedSkills, 0)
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
	return e.system + e.tools + e.agentsMD + e.skillsList + e.loadedSkills + e.messages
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
	if p < contextShownFrom {
		return "", false
	}
	return fmt.Sprintf("%d%% context", p), p >= contextWarnFrom
}

func (m *model) contextCommand(args []string) {
	if len(args) > 0 {
		m.commitInfo([]span{{"usage: /context, with no arguments", m.th.danger}})
		return
	}
	snap, err := m.session.Context.Context()
	if err != nil {
		m.commitError("couldn't measure the context: " + m.sanitize(err.Error()))
		return
	}
	e := estimateContext(snap)
	measured := snap.Used > 0
	used, approx, how := snap.Used, "", "measured from the last response"
	if !measured {
		used, approx, how = e.total(), "~", "estimated: no response yet in this conversation"
		if snap.Compacted {
			how = "estimated: no response since the conversation was compacted"
		}
	}
	head := fmt.Sprintf("%s%s tokens, %s; Zest doesn't know the context window of %s", approx, conversation.GroupDigits(used), how, m.reveal(snap.Model))
	if snap.Window > 0 {
		head = fmt.Sprintf("%s%s of %s tokens (%s), %s", approx, conversation.GroupDigits(used), conversation.GroupDigits(snap.Window), percent(used, snap.Window), how)
	}
	row := func(label, value string) []span {
		return []span{{fmt.Sprintf("%-*s", contextLabelSize, label), m.th.muted}, {value, m.th.plain}}
	}
	estimate := func(label string, tokens int64) []span {
		return row(label, "~"+conversation.GroupDigits(tokens))
	}
	rows := [][]span{
		{{"context  ", m.th.strong}, {head, m.th.plain}},
		estimate("system prompt", e.system),
		estimate("tool definitions", e.tools),
		estimate("AGENTS.md", e.agentsMD),
		estimate("skills list", e.skillsList),
		estimate("loaded skills", e.loadedSkills),
		estimate("messages", e.messages),
	}
	if snap.Window > 0 {
		rows = append(rows, row("free space", approx+conversation.GroupDigits(max(snap.Window-used, 0))))
	}
	note := fmt.Sprintf("~ marks an estimate, at about %d characters a token", charsPerToken)
	switch {
	case measured:
		note += "; messages are what the measured total leaves after the other parts"
	case snap.Compacted:
		note += "; the compaction summary isn't counted until the next response measures it"
	}
	m.commitInfo(append(rows, []span{{note, m.th.muted}})...)
}
