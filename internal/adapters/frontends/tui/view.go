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
	v := tea.View{ReportFocus: m.cfg.Notify.on()}
	m.drawn = drawnFrame{}
	if m.quitting || !m.ready {
		return v
	}
	if m.approval != nil {
		bottom := m.approvalBottom()
		lines := append([]string{""}, m.approvalLines(m.approvalRoom())...)
		lines = append(lines, bottom...)
		v.SetContent(strings.Join(lines, "\n"))
		return v
	}
	if m.panel != nil {
		lines := append([]string{""}, m.panelLines()...)
		lines = append(lines, m.approvalBottom()...)
		v.SetContent(strings.Join(lines, "\n"))
		return v
	}
	bottom := m.bottomLines()
	var top []string
	if m.live != nil {
		top = m.liveLines(m.height - len(bottom) - 2)
	}
	lines := []string{""}
	lines = append(lines, top...)
	above := len(lines) + m.inputOffset()
	lines = append(lines, bottom...)
	v.SetContent(strings.Join(lines, "\n"))
	if c := m.input.Cursor(); c != nil {
		c.Y += above
		v.Cursor = c
		m.drawn = newDrawnFrame(lines, c.Y)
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
	lines := renderMarkdown(closeOpenMarks(text), m.th, m.width-2)
	if len(lines) > room {
		lines = lines[len(lines)-room:]
		return gutter(span{"  ", m.th.plain}, "  ", lines, m.th.plain)
	}
	return gutter(span{glyphAssistant + " ", m.th.assistant}, "  ", lines, m.th.plain)
}

func (m *model) approvalBottom() []string {
	rule := m.th.rule.Render(strings.Repeat(ruleChar, max(m.width, 1)))
	return []string{rule, m.statusLine()}
}

func (m *model) approvalRoom() int {
	return m.height - len(m.approvalBottom()) - 1
}

func (m *model) recoveryInfo(bar string, inner int) []string {
	th := m.th
	call := m.approval.call
	identity := "Zest checked that it is the same process"
	if call.Identity != execSame {
		identity = "Zest can't confirm it is the same process: its leader is gone or was started at another time, so it won't terminate it"
	}
	return []string{
		bar + ansi.Truncate(spans(span{"process group ", th.muted}, span{fmt.Sprintf("%d", call.Launch.PGID), th.plain}, span{separator + "Zest stopped while it ran, so its result wasn't recorded", th.muted}), inner, ellipsis),
		bar + th.muted.Render(fit(identity, inner)),
	}
}

func (m *model) bottomLines() []string {
	var lines []string
	if m.run != nil || m.opening != nil {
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
	lines = append(lines, m.queuedLines()...)
	rule := m.th.rule.Render(strings.Repeat(ruleChar, max(m.width, 1)))
	lines = append(lines, rule)
	lines = append(lines, strings.Split(m.input.View(), "\n")...)
	if items := m.menuItems(); len(items) > 0 {
		lines = append(lines, m.menuLines(items, m.height-len(lines)-3)...)
	}
	lines = append(lines, rule, m.statusLine())
	return lines
}

func (m *model) inputOffset() int {
	n := 1 + len(m.queued)
	if m.run != nil || m.opening != nil {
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
	if m.run == nil {
		return m.openingLine(frame)
	}
	if m.run.stopping {
		return spans(span{frame + " ", th.warning}, span{"stopping" + ellipsis, th.warning})
	}
	label := m.run.label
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
	tokens := shortCount(m.usage.Tokens()) + " tok"
	cost := agentdomain.FormatMicroUSD(m.usage.CostMicroUSD)
	edits := "edits " + m.editsLabel()
	editsStyle := th.muted
	if m.editsOn {
		editsStyle = th.warning
	}
	fill, fillSep := m.contextLabel(), span{}
	if fill != "" {
		fillSep = span{separator, th.rule}
	}
	fixed := ansi.StringWidth(modelID) + ansi.StringWidth(mode) + ansi.StringWidth(edits) + ansi.StringWidth(tokens) + ansi.StringWidth(fillSep.text+fill) + ansi.StringWidth(cost) + 5*ansi.StringWidth(separator) + 1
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
		sep, span{edits, editsStyle},
		sep, span{tokens, th.muted},
		fillSep, span{fill, th.muted},
		sep, span{cost, th.muted},
	)
	return ansi.Truncate(line, max(m.width, 1), ellipsis)
}

const execSame = "same"

func (m *model) openingLine(frame string) string {
	th := m.th
	o := m.opening
	if o.stopping {
		return spans(span{frame + " ", th.warning}, span{"stopping" + ellipsis, th.warning})
	}
	label := "opening the session"
	if o.waiting != "" {
		label = o.waiting
	}
	elapsed := int(time.Since(o.started) / time.Second)
	return fit(spans(
		span{frame + " ", th.accent},
		span{label + " ", th.plain},
		span{fmt.Sprintf("%ds", elapsed), th.muted},
		span{separator, th.rule},
		span{"Ctrl+C to stop", th.muted},
	), m.width)
}
