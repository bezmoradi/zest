package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	repaintPause = 80 * time.Millisecond
	glyphEdit    = "✎"
	repeatNote   = "it repeats a command whose outcome is unknown after a crash, so it asks even under --yes; check its effects first"
)

type bodyLine struct {
	lead  span
	parts []span
}

func (a *pendingApproval) isEdit() bool {
	return a.kind == promptApproval && a.req.Action.Kind == permission.ActionEdit
}

func (m *model) offersAlways() bool {
	a := m.approval
	return a.kind == promptApproval && !a.isEdit() && a.req.Offer.AlwaysAllow && len(a.req.Shell.Words) > 0
}

func (m *model) offersAcceptEdits() bool {
	a := m.approval
	return a.isEdit() && a.req.Offer.AcceptEdits
}

func (m *model) promptTitle() string {
	a := m.approval
	switch {
	case a.kind == promptRecovery:
		return "A command from before the crash may still be running"
	case a.kind == promptDefaults:
		return "Add these to the allowlist?"
	case a.always != nil:
		return "Always allow this command?"
	case a.isEdit():
		return "Apply this edit?"
	}
	return "Run this command?"
}

func (m *model) approvalBody() []bodyLine {
	th := m.th
	var out []bodyLine
	add := func(lead span, text string, style lipgloss.Style) {
		out = append(out, m.exactLines(lead, text, style)...)
	}
	a := m.approval
	switch {
	case a.kind == promptRecovery:
		m.addCommand(add, a.call.Action.Command)
	case a.kind == promptDefaults:
		for _, e := range permission.DefaultEntries() {
			add(span{"", th.plain}, e.String(), th.command)
		}
		add(span{"to    ", th.muted}, m.reveal(m.cfg.Allowlist.Path()), th.plain)
	case a.always != nil:
		add(span{"adds  ", th.muted}, a.always.choices[a.always.index].String(), th.command)
		add(span{"to    ", th.muted}, m.reveal(a.req.Offer.AllowlistPath), th.plain)
	case a.isEdit():
		m.addEdit(add, a.req.Action.Edit)
	default:
		m.addCommand(add, a.req.Action.Command)
		if trap := a.req.Shell.PathTrap; trap != "" {
			add(span{"PATH  ", th.warning}, m.reveal(trap), th.warning)
		}
	}
	return out
}

func (m *model) exactLines(lead span, text string, style lipgloss.Style) []bodyLine {
	inner := m.width - 2
	leadWidth := ansi.StringWidth(lead.text)
	wrap := span{glyphWrap + strings.Repeat(" ", max(leadWidth, 2)-1), m.th.muted}
	rows := exactRows(expandTabs(text), inner-leadWidth, inner-ansi.StringWidth(wrap.text))
	out := make([]bodyLine, 0, len(rows))
	for i, row := range rows {
		l := lead
		if i > 0 {
			l = wrap
		}
		out = append(out, bodyLine{lead: l, parts: breakSpaces(row, i > 0, i < len(rows)-1, style, m.th.muted)})
	}
	return out
}

func (m *model) addCommand(add func(span, string, lipgloss.Style), command string) {
	th := m.th
	lead := span{glyphCommand + " ", th.command.Bold(true)}
	for line := range strings.SplitSeq(expandTabs(m.reveal(command)), "\n") {
		add(lead, line, th.command)
		lead = span{"  ", th.plain}
	}
}

func (m *model) addEdit(add func(span, string, lipgloss.Style), change permission.EditChange) {
	th := m.th
	path := m.reveal(change.Path)
	if path == "" {
		path = "(no path)"
	}
	where := change.Location.Describe()
	lead := span{glyphEdit + " ", th.command.Bold(true)}
	if ansi.StringWidth(path+separator+where) <= m.width-4 {
		add(lead, path+separator+where, th.plain)
	} else {
		add(lead, path, th.plain)
		add(span{"  ", th.plain}, strings.TrimLeft(separator, " ")+where, th.plain)
	}
	if change.Target != "" {
		add(span{"  ", th.plain}, "leads to "+m.reveal(change.Target), th.warning)
	}
	none := span{"", th.plain}
	if change.Location == permission.LocationOutside || change.Diff == "" {
		add(none, "old text:", th.muted)
		for line := range strings.SplitSeq(m.reveal(change.OldText), "\n") {
			add(span{"  ", th.plain}, line, th.danger)
		}
		add(none, "new text:", th.muted)
		for line := range strings.SplitSeq(m.reveal(change.NewText), "\n") {
			add(span{"  ", th.plain}, line, th.success)
		}
		return
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(m.reveal(change.Diff), "\n"), "\n") {
		style := th.plain
		switch {
		case strings.HasPrefix(line, "@@"):
			style = th.accent
		case strings.HasPrefix(line, "+"):
			style = th.success
		case strings.HasPrefix(line, "-"):
			style = th.danger
		}
		add(none, line, style)
	}
}

func (m *model) promptExtras(bar string, inner int) []string {
	a := m.approval
	th := m.th
	switch {
	case a.kind == promptRecovery:
		return m.recoveryInfo(bar, inner)
	case a.kind == promptDefaults, a.always != nil:
		return nil
	}
	var lines []string
	if hints := a.req.Shell.Hints; len(hints) > 0 && !a.isEdit() {
		texts := make([]string, len(hints))
		for i, h := range hints {
			texts[i] = string(h)
		}
		lines = append(lines, bar+fit(spans(span{"note: ", th.warning}, span{strings.Join(texts, separator), th.warning}), inner))
	}
	if a.req.OutcomeUnknownRepeat {
		lines = append(lines, bar+th.warning.Render(fit(glyphNotice+" "+repeatNote, inner)))
	}
	if !a.isEdit() {
		root := m.reveal(a.req.SessionRoot)
		lines = append(lines, bar+spans(span{"in ", th.muted}, span{fit(root, inner-3), th.plain}))
	}
	return lines
}

func (m *model) approvalWindow() (visible, total int, tooSmall bool) {
	total = len(m.approvalBody())
	room := m.approvalRoom()
	visible = room - 2 - len(m.promptExtras("", m.width-2))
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

func (m *model) resetApprovalView() tea.Cmd {
	a := m.approval
	a.scroll = 0
	a.seenAll = false
	a.repaint = true
	m.markApprovalSeen()
	id := a.id
	return tea.Tick(repaintPause, func(time.Time) tea.Msg { return repaintMsg{id: id} })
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
	return m.approval.seenAll && !m.approval.repaint && !tooSmall
}

func (m *model) approvalLines(room int) []string {
	a := m.approval
	th := m.th
	bar := th.warning.Render(approvalRule) + " "
	inner := m.width - 2
	title := bar + th.warning.Bold(true).Render(m.promptTitle())
	visible, total, tooSmall := m.approvalWindow()
	if tooSmall {
		way := "press n"
		if a.kind == promptRecovery {
			way = "press Ctrl+C"
		}
		lines := []string{title, bar + th.warning.Render(fit("the window is too small to show it all: make it taller, or "+way, inner))}
		if room < len(lines) {
			lines = lines[len(lines)-max(room, 1):]
		}
		return lines
	}
	body := m.approvalBody()
	lines := []string{title}
	for _, l := range body[a.scroll : a.scroll+visible] {
		if a.repaint {
			lines = append(lines, bar)
			continue
		}
		lines = append(lines, bar+spans(append([]span{l.lead}, l.parts...)...))
	}
	if visible < total {
		note := fmt.Sprintf("lines %d-%d of %d %s ↑ ↓ PgUp PgDn End scroll", a.scroll+1, a.scroll+visible, total, separator)
		if !a.seenAll {
			note += separator + "scroll to the end to approve"
		}
		lines = append(lines, bar+th.muted.Render(fit(note, inner)))
	}
	lines = append(lines, m.promptExtras(bar, inner)...)
	lines = append(lines, bar+ansi.Truncate(spans(m.promptKeys()...), inner, ellipsis))
	return lines
}

func (m *model) promptKeys() []span {
	a := m.approval
	th := m.th
	keyStyle, textStyle := th.strong, th.muted
	if !a.armed {
		keyStyle, textStyle = th.faint, th.faint
	}
	key := func(k, what string) []span {
		return []span{{k, keyStyle}, {" " + what, textStyle}}
	}
	sep := span{separator, th.rule}
	join := func(groups ...[]span) []span {
		var out []span
		for i, g := range groups {
			if i > 0 {
				out = append(out, sep)
			}
			out = append(out, g...)
		}
		return out
	}
	yes := func(what string) []span {
		return []span{{"y", keyStyle}, {" or ", textStyle}, {"Enter", keyStyle}, {" " + what, textStyle}}
	}
	stop := key("Ctrl+C", "stop the run")
	if !a.seenAll {
		what := "read the whole command first"
		if a.isEdit() {
			what = "read the whole edit first"
		}
		switch {
		case a.kind == promptRecovery:
			return join(key("↓", what), key("Ctrl+C", "don't resume"))
		case a.isEdit():
			return join(key("↓", what), key("n", "don't apply"), stop)
		case a.kind == promptDefaults:
			return join(key("↓", "read them all first"), key("n", "don't"))
		}
		return join(key("↓", what), key("n", "don't run"), stop)
	}
	switch {
	case a.kind == promptRecovery:
		groups := [][]span{key("w", "wait for it")}
		if a.call.Identity == execSame {
			groups = append(groups, key("t", "terminate it"))
		}
		groups = append(groups, key("c", "carry on, outcome unknown"), key("Ctrl+C", "don't resume"))
		return join(groups...)
	case a.kind == promptDefaults:
		return join(yes("add them"), key("n", "don't"))
	case a.always != nil:
		return join(yes("add it and run"), key("p", "prefix entry"), key("n", "back"), stop)
	case a.isEdit():
		groups := [][]span{yes("apply it")}
		if m.offersAcceptEdits() {
			groups = append(groups, key("e", "accept edits in the project"))
		}
		return join(append(groups, key("n", "don't apply"), stop)...)
	}
	groups := [][]span{yes("run it")}
	if m.offersAlways() {
		groups = append(groups, key("a", "always allow"))
	}
	return join(append(groups, key("n", "don't run"), stop)...)
}
