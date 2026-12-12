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
	if c := m.input.Cursor(); c != nil && m.focus.shows() {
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
	return []string{rule, m.statusLine(false)}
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
	lines = append(lines, strings.Split(m.inputView(), "\n")...)
	if items := m.menuItems(); len(items) > 0 {
		lines = append(lines, m.menuLines(items, m.height-len(lines)-3)...)
	}
	lines = append(lines, rule, m.statusLine(m.input.Value() == ""))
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

const (
	commandsHint = "/ for commands"
	hintGap      = 2
)

func (m *model) statusLine(hint bool) string {
	th := m.th
	info := m.session.Info
	sep := span{separator, th.rule}
	name := m.friendlyModel(info.Model)
	if m.next != "" {
		name += " → " + m.friendlyModel(m.next)
	}
	cost := m.costItem()
	root := shortPath(m.reveal(info.Root), m.home)
	flags := m.statusFlags(editsKeyHint)
	fixed := statusFixed(name, cost, flags)
	if m.width < fixed+ansi.StringWidth(root) {
		flags = m.statusFlags("")
		fixed = statusFixed(name, cost, flags)
	}
	left := span{" ", th.plain}
	if hint && m.width >= fixed+ansi.StringWidth(root)+ansi.StringWidth(commandsHint)+hintGap {
		left.text += commandsHint
		left.style = th.muted
	}
	if room := m.width - fixed; ansi.StringWidth(root) > room {
		root = ansi.TruncateLeft(root, ansi.StringWidth(root)-max(room-1, 1), ellipsis)
	}
	parts := append([]span{{name, th.accent}, sep, {root, th.muted}}, flags...)
	right := spans(append(parts, sep, span{cost, th.muted}, span{" ", th.plain})...)
	pad := max(m.width-ansi.StringWidth(left.text)-ansi.StringWidth(right), 0)
	line := spans(left, span{strings.Repeat(" ", pad), th.plain}) + right
	return ansi.Truncate(line, max(m.width, 1), ellipsis)
}

const editsKeyHint = " (Shift+Tab to turn off)"

func (m *model) statusFlags(editsHint string) []span {
	th := m.th
	sep := span{separator, th.rule}
	var flags []span
	if m.cfg.Yes {
		flags = append(flags, sep, span{"--yes", th.warning})
	}
	if m.editsOn {
		flags = append(flags, sep, span{"accepting edits" + editsHint, th.warning})
	}
	if fill, warn := m.contextStatus(); fill != "" {
		style := th.muted
		if warn {
			style = th.warning
		}
		flags = append(flags, sep, span{fill, style})
	}
	return flags
}

func statusFixed(name, cost string, flags []span) int {
	fixed := ansi.StringWidth(name) + 2*ansi.StringWidth(separator) + ansi.StringWidth(cost) + 2
	for _, f := range flags {
		fixed += ansi.StringWidth(f.text)
	}
	return fixed
}

func (m *model) costItem() string {
	limit := m.cfg.MaxRunCostMicroUSD
	if m.run == nil || limit <= 0 {
		return agentdomain.FormatMicroUSD(m.usage.CostMicroUSD)
	}
	return "run " + agentdomain.FormatMicroUSD(m.usage.CostMicroUSD-m.run.startCostMicroUSD) + " of " + limitUSD(limit)
}

func limitUSD(microUSD int64) string {
	if microUSD%1_000_000 == 0 {
		return fmt.Sprintf("$%d", microUSD/1_000_000)
	}
	return agentdomain.FormatMicroUSD(microUSD)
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
