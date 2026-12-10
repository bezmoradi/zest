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
	if m.approval != nil {
		bottom := m.approvalBottom()
		lines := append([]string{""}, m.approvalLines(m.approvalRoom())...)
		lines = append(lines, bottom...)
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

const (
	approvalFixedLines = 3
	recoveryFixedLines = 4
	repeatNote         = "it repeats a command whose outcome is unknown after a crash, so it asks even under --yes; check its effects first"
)

func (m *model) promptFixedLines() int {
	if m.approval.kind == promptRecovery {
		return recoveryFixedLines
	}
	if m.approval.req.OutcomeUnknownRepeat {
		return approvalFixedLines + 1
	}
	return approvalFixedLines
}

func (m *model) promptText() string {
	if m.approval.kind == promptRecovery {
		return m.approval.call.Action.Command
	}
	return m.approval.req.Action.Command
}

func (m *model) approvalBottom() []string {
	rule := m.th.rule.Render(strings.Repeat(ruleChar, max(m.width, 1)))
	return []string{rule, m.statusLine()}
}

func (m *model) approvalRoom() int {
	return m.height - len(m.approvalBottom()) - 1
}

func (m *model) approvalCommand() []string {
	inner := m.width - 2
	var command []string
	for line := range strings.SplitSeq(expandTabs(m.reveal(m.promptText())), "\n") {
		command = append(command, wrapLines(line, inner-2)...)
	}
	return command
}

func (m *model) approvalWindow() (visible, total int, tooSmall bool) {
	total = len(m.approvalCommand())
	room := m.approvalRoom()
	visible = room - m.promptFixedLines()
	if visible < total {
		visible--
	}
	if visible < 1 {
		return 0, total, true
	}
	return min(visible, total), total, false
}

func (m *model) markApprovalSeen() {
	a := m.approval
	if a == nil {
		return
	}
	visible, total, tooSmall := m.approvalWindow()
	if tooSmall {
		return
	}
	a.scroll = min(max(a.scroll, 0), total-visible)
	if a.scroll+visible >= total {
		a.seenAll = true
	}
}

func (m *model) scrollApproval(delta int) {
	a := m.approval
	visible, total, tooSmall := m.approvalWindow()
	if tooSmall {
		return
	}
	a.scroll = min(max(a.scroll+delta, 0), total-visible)
	m.markApprovalSeen()
}

func (m *model) mayApprove() bool {
	_, _, tooSmall := m.approvalWindow()
	return m.approval.seenAll && !tooSmall
}

func (m *model) approvalLines(room int) []string {
	a := m.approval
	th := m.th
	bar := th.warning.Render(approvalRule) + " "
	inner := m.width - 2
	titleText := "Run this command?"
	if a.kind == promptRecovery {
		titleText = "A command from before the crash may still be running"
	}
	title := bar + th.warning.Bold(true).Render(titleText)
	visible, total, tooSmall := m.approvalWindow()
	if tooSmall {
		way := "press n"
		if a.kind == promptRecovery {
			way = "press Ctrl+C"
		}
		lines := []string{title, bar + th.warning.Render(fit("the window is too small to show the command: make it taller, or "+way, inner))}
		if room < len(lines) {
			lines = lines[len(lines)-max(room, 1):]
		}
		return lines
	}
	command := m.approvalCommand()
	lines := []string{title}
	for i, line := range command[a.scroll : a.scroll+visible] {
		lead := span{"  ", th.plain}
		if a.scroll+i == 0 {
			lead = span{glyphCommand + " ", th.command.Bold(true)}
		}
		lines = append(lines, bar+spans(lead, span{line, th.command}))
	}
	if visible < total {
		note := fmt.Sprintf("lines %d-%d of %d %s ↑ ↓ PgUp PgDn End scroll", a.scroll+1, a.scroll+visible, total, separator)
		if !a.seenAll {
			note += separator + "scroll to the end to approve"
		}
		lines = append(lines, bar+th.muted.Render(fit(note, inner)))
	}
	if a.kind == promptRecovery {
		lines = append(lines, m.recoveryInfo(bar, inner)...)
	} else {
		if a.req.OutcomeUnknownRepeat {
			lines = append(lines, bar+th.warning.Render(fit(glyphNotice+" "+repeatNote, inner)))
		}
		root := m.reveal(a.req.SessionRoot)
		lines = append(lines, bar+spans(span{"in ", th.muted}, span{fit(root, inner-3), th.plain}))
	}
	keyStyle := th.strong
	textStyle := th.muted
	if !a.armed {
		keyStyle = th.faint
		textStyle = th.faint
	}
	var parts []span
	switch {
	case !a.seenAll:
		parts = []span{{"↓", keyStyle}, {" read the whole command first", textStyle}, {separator, th.rule}}
	case a.kind == promptRecovery:
		parts = []span{{"w", keyStyle}, {" wait for it", textStyle}, {separator, th.rule}}
		if a.call.Identity == execSame {
			parts = append(parts, span{"t", keyStyle}, span{" terminate it", textStyle}, span{separator, th.rule})
		}
		parts = append(parts, span{"c", keyStyle}, span{" carry on, outcome unknown", textStyle}, span{separator, th.rule})
	default:
		parts = []span{{"y", keyStyle}, {" or ", textStyle}, {"Enter", keyStyle}, {" run it", textStyle}, {separator, th.rule}}
	}
	if a.kind == promptRecovery {
		parts = append(parts, span{"Ctrl+C", keyStyle}, span{" don't resume", textStyle})
	} else {
		parts = append(parts, span{"n", keyStyle}, span{" don't run", textStyle}, span{separator, th.rule}, span{"Ctrl+C", keyStyle}, span{" stop the run", textStyle})
	}
	lines = append(lines, bar+ansi.Truncate(spans(parts...), inner, ellipsis))
	return lines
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
	rule := m.th.rule.Render(strings.Repeat(ruleChar, max(m.width, 1)))
	lines = append(lines, rule)
	lines = append(lines, strings.Split(m.input.View(), "\n")...)
	lines = append(lines, rule, m.statusLine())
	return lines
}

func (m *model) inputOffset() int {
	n := 1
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
