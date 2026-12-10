package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

var frames = []string{"▰▱▱", "▰▰▱", "▰▰▰", "▱▰▰", "▱▱▰", "▱▱▱"}

func (m *model) View() tea.View {
	var v tea.View
	if m.quitting || !m.ready {
		return v
	}
	bottom := m.bottomLines()
	var middle []string
	if m.approval != nil {
		middle = m.approvalLines(m.height - len(bottom) - 1)
	}
	var top []string
	if m.live != nil {
		room := m.height - len(bottom) - len(middle) - 2
		top = m.liveLines(room)
	}
	lines := []string{""}
	lines = append(lines, top...)
	if len(top) > 0 && len(middle) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, middle...)
	above := len(lines) + m.inputOffset()
	lines = append(lines, bottom...)
	v.SetContent(strings.Join(lines, "\n"))
	if m.approval == nil {
		if c := m.input.Cursor(); c != nil {
			c.Y += above
			v.Cursor = c
		}
	}
	return v
}

func (m *model) liveLines(room int) []string {
	if room < 1 {
		return nil
	}
	text := strings.Trim(m.live.text.String(), "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	lines := wrapLines(text, m.width-2)
	if len(lines) > room {
		lines = lines[len(lines)-room:]
		return gutter(span{"  ", m.th.plain}, "  ", lines, m.th.plain)
	}
	return gutter(span{glyphAssistant + " ", m.th.assistant}, "  ", lines, m.th.plain)
}

func (m *model) approvalLines(room int) []string {
	a := m.approval
	th := m.th
	bar := th.warning.Render(approvalRule) + " "
	inner := m.width - 2
	var command []string
	for line := range strings.SplitSeq(expandTabs(m.reveal(a.req.Action.Command)), "\n") {
		command = append(command, wrapLines(line, inner-2)...)
	}
	maxCommand := max(room-3, 1)
	hidden := 0
	if len(command) > maxCommand {
		keep := max(maxCommand-1, 1)
		hidden = len(command) - keep
		command = command[:keep]
	}
	lines := []string{bar + th.warning.Bold(true).Render("Run this command?")}
	for i, line := range command {
		lead := span{"  ", th.plain}
		if i == 0 {
			lead = span{glyphCommand + " ", th.command.Bold(true)}
		}
		lines = append(lines, bar+spans(lead, span{line, th.command}))
	}
	if hidden > 0 {
		lines = append(lines, bar+th.muted.Render(fit(fmt.Sprintf("%s %s; the whole command is printed above", ellipsis, plural(hidden, "more line", "more lines")), inner)))
	}
	root := m.reveal(a.req.SessionRoot)
	lines = append(lines, bar+spans(span{"in ", th.muted}, span{fit(root, inner-3), th.plain}))
	keyStyle := th.strong
	textStyle := th.muted
	if !a.armed {
		keyStyle = th.faint
		textStyle = th.faint
	}
	hint := spans(
		span{"y", keyStyle}, span{" or ", textStyle}, span{"Enter", keyStyle}, span{" run it", textStyle}, span{separator, th.rule},
		span{"n", keyStyle}, span{" don't run", textStyle}, span{separator, th.rule},
		span{"Ctrl+C", keyStyle}, span{" stop the run", textStyle},
	)
	lines = append(lines, bar+ansi.Truncate(hint, inner, ellipsis))
	return lines
}

func (m *model) bottomLines() []string {
	var lines []string
	if m.run != nil {
		lines = append(lines, m.activityLine())
	}
	if m.hint != "" {
		style := m.th.muted
		lead := span{"  ", m.th.plain}
		if m.hintWarn {
			style = m.th.warning
			lead = span{glyphNotice + " ", m.th.warning.Bold(true)}
		}
		lines = append(lines, spans(lead, span{fit(m.hint, m.width-2), style}))
	}
	rule := m.th.rule.Render(strings.Repeat(ruleChar, max(m.width, 1)))
	lines = append(lines, rule)
	lines = append(lines, strings.Split(m.input.View(), "\n")...)
	lines = append(lines, rule, m.statusLine())
	return lines
}

func (m *model) inputOffset() int {
	n := 1
	if m.run != nil {
		n++
	}
	if m.hint != "" {
		n++
	}
	return n
}

func (m *model) activityLine() string {
	th := m.th
	frame := frames[m.frame%len(frames)]
	if m.run.stopping {
		return spans(span{frame + " ", th.warning}, span{"stopping" + ellipsis, th.warning})
	}
	label := "working"
	if m.approval != nil {
		frame = frames[0]
		label = "waiting for your answer"
	}
	elapsed := int(time.Since(m.run.started) / time.Second)
	return fit(spans(
		span{frame + " ", th.accent},
		span{label + " ", th.plain},
		span{fmt.Sprintf("%ds", elapsed), th.muted},
		span{separator, th.rule},
		span{"Ctrl+C to stop", th.muted},
	), m.width)
}

func (m *model) statusLine() string {
	th := m.th
	info := m.session.Info
	mode, modeStyle := "ask", th.muted
	if m.cfg.Yes {
		mode, modeStyle = "--yes", th.warning
	}
	modelID := m.reveal(info.Model)
	if m.next != "" {
		modelID += " → " + m.reveal(m.next)
	}
	tokens := shortCount(totalTokens(m.usage)) + " tok"
	cost := agentdomain.FormatMicroUSD(m.usage.CostMicroUSD)
	fixed := ansi.StringWidth(modelID) + ansi.StringWidth(mode) + ansi.StringWidth(tokens) + ansi.StringWidth(cost) + 4*ansi.StringWidth(separator) + 1
	root := shortPath(m.reveal(info.Root), m.home)
	if room := m.width - fixed; ansi.StringWidth(root) > room {
		root = ansi.TruncateLeft(root, ansi.StringWidth(root)-max(room-1, 1), ellipsis)
	}
	sep := span{separator, th.rule}
	line := spans(
		span{" ", th.plain},
		span{modelID, th.accent},
		sep, span{root, th.muted},
		sep, span{mode, modeStyle},
		sep, span{tokens, th.muted},
		sep, span{cost, th.muted},
	)
	return ansi.Truncate(line, max(m.width, 1), ellipsis)
}
