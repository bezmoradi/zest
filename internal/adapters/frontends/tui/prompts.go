package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	toApprove    = "scroll to the end to approve"
	repaintPause = 80 * time.Millisecond

	scrollNoteRows = 1

	glyphEdit  = "✎"
	sessionAsk = "Run this command now, and don't ask again for this exact command in this session?"
	repeatNote = "it repeats %s whose outcome is unknown, so it asks even under autopilot; check its effects first"
)

type bodyLine struct {
	lead  span
	parts []span
}

func (a *pendingApproval) isEdit() bool {
	return a.kind == promptApproval && !a.batch && a.req.Action.Kind == permission.ActionEdit
}

func (a *pendingApproval) batchCalls() []permission.ApprovalRequest {
	return append([]permission.ApprovalRequest{a.req}, a.req.Batch...)
}

func (m *model) offersAlways() bool {
	a := m.approval
	return a.kind == promptApproval && !a.batch && !a.session && !a.isEdit() && a.req.Offer.AlwaysAllow && (len(a.req.Shell.Words) > 0 || a.isTool())
}

func (m *model) offersSession() bool {
	a := m.approval
	return a.kind == promptApproval && !a.batch && !a.session && !a.isEdit() && !a.isTool() && a.req.Offer.AllowSession && len(a.req.Shell.Words) > 0
}

func (m *model) offersBatch() bool {
	a := m.approval
	return a.kind == promptApproval && !a.batch && !a.session && a.always == nil && len(a.req.Batch) > 0
}

func (m *model) batchPathsKnown() bool {
	for _, call := range m.approval.batchCalls() {
		if call.Action.Kind == permission.ActionEdit && call.Action.Edit.Path == "" {
			return false
		}
	}
	return true
}

func (m *model) promptTitle() string {
	title := m.actionTitle()
	if asker := m.approval.req.Who(); asker != "" && m.approval.kind == promptApproval {
		return "The " + m.sanitize(asker) + " asks: " + title
	}
	return title
}

func (m *model) promptTitleRows(bar string, inner int) []string {
	return barred(bar, wrapSpans([]span{{m.promptTitle(), m.th.warning.Bold(true)}}, inner))
}

func (m *model) actionTitle() string {
	a := m.approval
	switch {
	case a.kind == promptRecovery && a.call.Agent == session.AgentBuilder:
		return "A builder's command from before the crash may still be running"
	case a.kind == promptRecovery && a.call.ParentCallID != "":
		return "A /review reviewer's command from before the crash may still be running"
	case a.kind == promptRecovery:
		return "A command from before the crash may still be running"
	case a.kind == promptDefaults:
		if len(a.defaults) == 1 {
			return "Add this to the allowlist?"
		}
		return "Add these to the allowlist?"
	case a.kind == promptLeftovers:
		return "Stop these commands a crashed session left running?"
	case a.kind == promptLeave:
		return leaveTitle
	case a.kind == promptQuestion:
		return "Question from the extension " + m.sanitize(a.question.Entry)
	case a.batch:
		return fmt.Sprintf("Allow these %d calls?", len(a.req.Batch)+1)
	case a.always != nil:
		return "Always allow this command?"
	case a.session:
		return sessionAsk
	case a.isEdit() && a.req.Action.Edit.Change != "":
		return "Change this file?"
	case a.isEdit():
		return "Apply this edit?"
	case a.isMCP():
		return "Call this MCP tool?"
	case a.isExtension():
		return "Call this extension tool?"
	case a.isRead():
		return "Read this file?"
	case a.isSearch():
		return searchTitle(a.req.Action.Read.Location)
	case a.req.Action.Background:
		return "Run this command in the background?"
	}
	return "Run this command?"
}

func (m *model) approvalBody() []bodyLine {
	th := m.th
	var out []bodyLine
	add := func(lead span, text string, style lipgloss.Style) {
		out = append(out, m.exactLines(lead, text, style)...)
	}
	prose := func(lead span, text string, style lipgloss.Style) {
		out = append(out, m.proseLines(lead, text, style)...)
	}
	a := m.approval
	switch {
	case a.kind == promptQuestion:
		return m.questionBody()
	case a.kind == promptRecovery:
		m.addCommand(add, a.call.Action.Command)
	case a.kind == promptDefaults:
		for _, e := range a.defaults {
			add(span{"", th.plain}, plainEntry(e), th.command)
		}
		add(span{"to    ", th.muted}, m.revealLine(m.cfg.Allowlist.Path()), th.plain)
	case a.kind == promptLeftovers:
		for _, l := range a.leftovers {
			add(span{"", th.plain}, l.Command, th.command)
			add(span{"", th.plain}, fmt.Sprintf("process group %d, session %s", l.Launch.PGID, l.SessionID), th.muted)
		}
	case a.kind == promptLeave:
		prose(span{"", th.plain}, leaveMeans, th.plain)
	case a.batch:
		m.addBatch(add, prose, a.batchCalls())
	case a.always != nil:
		entry := a.always.choices[a.always.index]
		add(span{"adds  ", th.muted}, entry.String(), th.command)
		if means := entry.PrefixMeans(); means != "" {
			m.addPrefixMeans(add, prose, "allows "+m.revealLine(means))
		}
		add(span{"to    ", th.muted}, m.revealLine(a.req.Offer.AllowlistPath), th.plain)
	case a.isEdit():
		m.addEdit(add, a.req.Action.Edit)
	case a.isMCP():
		m.addMCPCall(add, a.req.Action.MCP)
	case a.isExtension():
		m.addExtensionCall(add, a.req.Action)
	case a.isRead():
		m.addRead(add, a.req.Action.Read)
	case a.isSearch():
		m.addSearch(add, a.req.Action)
	default:
		m.addCommand(add, a.req.Action.Command)
		if trap := a.req.Shell.PathTrap; trap != "" {
			add(span{"PATH  ", th.warning}, m.reveal(trap), th.warning)
		}
		if a.req.Action.Background {
			prose(span{"note  ", th.warning}, permission.BackgroundLifetime+"; /shells stop <id> stops it sooner", th.warning)
		}
	}
	if a.kind == promptApproval && !a.batch && a.always == nil {
		m.addWarnings(prose, a.req.Warnings)
	}
	if a.kind == promptApproval && a.req.Extension != "" {
		prose(span{"", th.plain}, "asked by the extension "+m.sanitize(a.req.Extension), th.warning)
	}
	if a.kind == promptApproval && !a.batch && a.always == nil && a.req.Reason != "" {
		prose(span{"", th.plain}, m.sanitize(a.req.Reason), th.muted)
	}
	return out
}

func (m *model) addPrefixMeans(add, prose func(span, string, lipgloss.Style), means string) {
	lead := span{"", m.th.plain}
	words, prefix, _ := strings.Cut(means, permission.PrefixCovers)
	if cellWidth(means) > m.width-2 {
		prose(lead, words+strings.TrimSpace(permission.PrefixCovers), m.th.plain)
		means = prefix
	}
	add(lead, means, m.th.plain)
}

func (m *model) proseLines(lead span, text string, style lipgloss.Style) []bodyLine {
	leadWidth := cellWidth(lead.text)
	indent := span{strings.Repeat(" ", leadWidth), m.th.plain}
	rows := wrapRuns([]run{{span: span{text, lipgloss.NewStyle()}}}, m.width-2-leadWidth)
	out := make([]bodyLine, 0, len(rows))
	for i, row := range rows {
		l := lead
		if i > 0 {
			l = indent
		}
		out = append(out, bodyLine{lead: l, parts: []span{{row, style}}})
	}
	return out
}

func (m *model) exactLines(lead span, text string, style lipgloss.Style) []bodyLine {
	inner := m.width - 2
	leadWidth := cellWidth(lead.text)
	wrap := span{glyphWrap + strings.Repeat(" ", max(leadWidth, 2)-1), m.th.muted}
	line := spacedText(text)
	rows := exactRows(line.text, inner-leadWidth, inner-cellWidth(wrap.text))
	out := make([]bodyLine, 0, len(rows))
	start := 0
	for i, row := range rows {
		l := lead
		if i > 0 {
			l = wrap
		}
		marks := line.rowMarks(start, row, i > 0, i < len(rows)-1)
		start += len(row)
		out = append(out, bodyLine{lead: l, parts: markedSpans(row, marks, style, m.th.muted)})
	}
	return out
}

func (m *model) addCommand(add func(span, string, lipgloss.Style), command string) {
	th := m.th
	lead := span{glyphCommand + " ", th.command.Bold(true)}
	for line := range strings.SplitSeq(m.revealExact(command), "\n") {
		add(lead, permission.MarkTabs(line), th.command)
		lead = span{"  ", th.plain}
	}
}

func (m *model) addBatch(add, prose func(span, string, lipgloss.Style), calls []permission.ApprovalRequest) {
	th := m.th
	for i, call := range calls {
		what := "command"
		if call.Action.Kind == permission.ActionEdit {
			what = "edit"
		}
		add(span{"", th.plain}, fmt.Sprintf("call %d of %d%s%s", i+1, len(calls), separator, what), th.muted)
		m.addBatchCall(add, prose, call)
		m.addWarnings(prose, call.Warnings)
		if call.Reason != "" {
			prose(span{"", th.plain}, m.sanitize(call.Reason), th.muted)
		}
	}
}

func (m *model) addWarnings(prose func(span, string, lipgloss.Style), warnings []string) {
	for _, line := range warnings {
		prose(span{glyphHook + " ", m.th.warning}, m.sanitize(line), m.th.warning)
	}
}

func (m *model) addBatchCall(add, prose func(span, string, lipgloss.Style), call permission.ApprovalRequest) {
	th := m.th
	if call.Action.Kind == permission.ActionEdit {
		m.addEdit(add, call.Action.Edit)
		return
	}
	m.addCommand(add, call.Action.Command)
	if trap := call.Shell.PathTrap; trap != "" {
		add(span{"PATH  ", th.warning}, m.reveal(trap), th.warning)
	}
	if hints := call.Shell.Hints; len(hints) > 0 {
		texts := make([]string, len(hints))
		for j, h := range hints {
			texts[j] = string(h)
		}
		prose(span{"note  ", th.warning}, strings.Join(texts, separator), th.warning)
	}
}

func (m *model) addEdit(add func(span, string, lipgloss.Style), change permission.EditChange) {
	th := m.th
	path := m.revealLine(change.Path)
	if path == "" {
		path = "(no path)"
	}
	where := change.Location.Describe()
	lead := span{glyphEdit + " ", th.command.Bold(true)}
	if cellWidth(path+separator+where) <= m.width-4 {
		add(lead, path+separator+where, th.plain)
	} else {
		add(lead, path, th.plain)
		add(span{"  ", th.plain}, strings.TrimLeft(separator, " ")+where, th.plain)
	}
	if change.Target != "" {
		add(span{"  ", th.plain}, "leads to "+m.revealLine(change.Target), th.warning)
	}
	none := span{"", th.plain}
	if change.Change != "" {
		add(none, "change: "+m.reveal(change.Change), th.plain)
		return
	}
	if change.Location == permission.LocationOutside || change.Diff == "" {
		removed, added := permission.MarkSpacingChanges(strings.Split(m.revealExact(change.OldText), "\n"), strings.Split(m.revealExact(change.NewText), "\n"))
		addText := func(lines []string, style lipgloss.Style) {
			for _, line := range lines {
				add(span{"  ", th.plain}, line, style)
			}
		}
		add(none, "old text:", th.muted)
		addText(removed, th.danger)
		add(none, "new text:", th.muted)
		addText(added, th.success)
		return
	}
	for _, line := range permission.ShortenLongLines(permission.MarkDiffSpacing(strings.Split(strings.TrimSuffix(m.escapeMarks(m.cfg.Sanitizer.RevealDiff(change.Diff, change.Path)), "\n"), "\n"))) {
		style := th.plain
		switch {
		case strings.HasPrefix(line, "@@"):
			style = th.accent
		case strings.HasPrefix(line, permission.NotShownMark):
			style = th.muted
		case strings.HasPrefix(line, "+"):
			style = th.success
		case strings.HasPrefix(line, "-"):
			style = th.danger
		}
		add(none, line, style)
	}
}

func (m *model) promptExtras(bar string, inner int) []string {
	return append(m.promptFacts(bar, inner), barred(bar, m.textRows(inner))...)
}

func (m *model) promptFacts(bar string, inner int) []string {
	a := m.approval
	th := m.th
	switch {
	case a.kind == promptRecovery:
		return m.recoveryInfo(bar, inner)
	case a.kind == promptDefaults, a.kind == promptLeftovers, a.kind == promptLeave, a.kind == promptQuestion, a.always != nil:
		return nil
	case a.batch:
		for _, call := range a.batchCalls() {
			if call.Action.Kind == permission.ActionCommand {
				return barred(bar, wrapSpans([]span{{"in ", th.muted}, {m.reveal(call.RunsIn()), th.plain}}, inner))
			}
		}
		return nil
	}
	var lines []string
	if a.req.Waiting != nil {
		if n := a.req.Waiting(); n > 0 {
			lines = append(lines, barred(bar, wrapSpans([]span{{agentdomain.CountOf(n, "more approval waiting", "more approvals waiting"), th.muted}}, inner))...)
		}
	}
	if hints := a.req.Shell.Hints; len(hints) > 0 && !a.isEdit() {
		texts := make([]string, len(hints))
		for i, h := range hints {
			texts[i] = string(h)
		}
		lines = append(lines, barred(bar, wrapSpans([]span{{"note: " + strings.Join(texts, separator), th.warning}}, inner))...)
	}
	if a.req.OutcomeUnknownRepeat {
		lines = append(lines, barred(bar, wrapSpans([]span{{glyphNotice + " " + fmt.Sprintf(repeatNote, repeatedAction(a.req.Action.Kind)), th.warning}}, inner))...)
	}
	if !a.isEdit() && !a.isTool() && !a.isRead() && !a.isSearch() {
		lines = append(lines, barred(bar, wrapSpans([]span{{"in ", th.muted}, {m.reveal(a.req.RunsIn()), th.plain}}, inner))...)
	}
	return lines
}

func keyRows(parts []span, sepStyle lipgloss.Style, width int) []string {
	var groups [][]span
	group := []span{}
	for _, p := range parts {
		if p.text == separator {
			groups = append(groups, group)
			group = []span{}
			continue
		}
		group = append(group, p)
	}
	groups = append(groups, group)
	var rows []string
	var row []span
	used := 0
	for _, g := range groups {
		size := 0
		for _, p := range g {
			size += cellWidth(p.text)
		}
		if len(row) > 0 && used+cellWidth(separator)+size > width {
			rows = append(rows, wrapSpans(row, width)...)
			row, used = nil, 0
		}
		if len(row) > 0 {
			row = append(row, span{separator, sepStyle})
			used += cellWidth(separator)
		}
		row = append(row, g...)
		used += size
	}
	return append(rows, wrapSpans(row, width)...)
}

func barred(bar string, rows []string) []string {
	for i, row := range rows {
		rows[i] = bar + row
	}
	return rows
}

func (m *model) approvalWindow() (visible, total int, tooSmall bool) {
	inner := m.width - 2
	total = len(m.approvalBody())
	seenKeys := len(keyRows(m.promptKeys(true), m.th.rule, inner))
	unseenKeys := len(keyRows(m.promptKeys(false), m.th.rule, inner))
	room := m.approvalRoom() - len(m.promptTitleRows("", inner)) - len(m.promptExtras("", inner))
	if total <= room-seenKeys {
		return total, total, false
	}
	visible = room - max(seenKeys, unseenKeys) - scrollNoteRows
	if visible < 1 {
		return 0, total, true
	}
	return visible, total, false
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
	a.scrolled = a.scrolled || visible < total && a.scroll+visible >= total
}

func (m *model) resetApprovalView() tea.Cmd {
	a := m.approval
	a.scroll = 0
	a.scrolled = false
	a.repaint = true
	a.viewed = time.Now()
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

func (m *model) pageApproval(pages int) {
	visible, _, _ := m.approvalWindow()
	m.scrollApproval(pages * max(visible-1, 1))
}

func (m *model) mayApprove() bool {
	return m.readAll() && !m.approval.repaint && time.Since(m.approval.viewed) >= keyGuard && m.narrowWidth == 0
}

func (m *model) readAll() bool {
	visible, total, tooSmall := m.approvalWindow()
	return !tooSmall && (m.approval.scrolled || visible >= total)
}

func (m *model) approvalLines(room int) []string {
	a := m.approval
	th := m.th
	bar := th.warning.Render(approvalRule) + " "
	inner := m.width - 2
	title := m.promptTitleRows(bar, inner)
	visible, total, tooSmall := m.approvalWindow()
	if tooSmall {
		way := "press n"
		switch a.kind {
		case promptRecovery:
			way = "press Ctrl+C"
		case promptQuestion:
			way = "press Esc"
		}
		if a.texting {
			way = "press Esc to go back to the answers"
		}
		var rows []string
		for _, row := range wrapLines(way+", or make the window taller to see all of it", inner) {
			rows = append(rows, bar+th.warning.Render(row))
		}
		if spare := room - len(rows); spare > 0 {
			return append(title[:min(spare, len(title))], rows...)
		}
		return rows[:max(room, 1)]
	}
	top := min(a.scroll, total-visible)
	lines := title
	for _, l := range m.approvalBody()[top : top+visible] {
		if a.repaint {
			lines = append(lines, bar)
			continue
		}
		lines = append(lines, bar+spans(append([]span{l.lead}, l.parts...)...))
	}
	if visible < total {
		at := fmt.Sprintf("lines %d-%d of %d", top+1, top+visible, total)
		keys := at + separator + "↑ ↓ PgUp PgDn End scroll"
		notes := []string{keys, at + separator + "↑ ↓ to scroll", at}
		if !m.readAll() {
			notes = append([]string{keys + separator + toApprove, at + separator + toApprove}, notes...)
		}
		lines = append(lines, bar+th.muted.Render(firstFitting(notes, inner)))
	}
	lines = append(lines, m.promptExtras(bar, inner)...)
	lines = append(lines, barred(bar, keyRows(m.promptKeys(m.readAll()), m.th.rule, inner))...)
	return lines
}

func (m *model) promptKeys(seenAll bool) []span {
	a := m.approval
	th := m.th
	keyStyle, textStyle := th.strong, th.muted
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
	no := func(what string) []span {
		return []span{{"n", keyStyle}, {" or ", textStyle}, {"Esc", keyStyle}, {" " + what, textStyle}}
	}
	stop := key("Ctrl+C", "stop")
	if held := m.heldKeys(); held != nil {
		return held
	}
	switch {
	case a.texting && m.takesText():
		return join(key("Enter", "send it"), key("Esc", "back to answers"))
	case a.texting:
		return join([]span{{"Enter", keyStyle}, {" or ", textStyle}, {"Esc", keyStyle}, {" keep it and answer", textStyle}})
	case a.kind == promptQuestion:
		return m.questionKeys(key, join)
	}
	calls := len(a.req.Batch) + 1
	var all []span
	if m.offersBatch() {
		all = key("b", fmt.Sprintf("all %d", calls))
	}
	if !seenAll {
		what := "read the whole command first"
		if a.isEdit() {
			what = "read the whole edit first"
		}
		switch {
		case a.kind == promptRecovery:
			return join(key("↓", what), key("Ctrl+C", "don't resume"))
		case a.always != nil, a.session:
			return join(key("↓", what), no("back"), stop)
		case a.batch:
			return join(key("↓", fmt.Sprintf("read all %d first", calls)), no(fmt.Sprintf("deny all %d", calls)), key("o", "one at a time"), stop)
		case a.isEdit():
			return join(withBatch(all, key("↓", what), no("don't apply"), stop)...)
		case a.isRead():
			return join(key("↓", "see the whole request first"), no("don't read"), stop)
		case a.isSearch():
			return join(key("↓", "see the whole request first"), no("don't search"), stop)
		case a.kind == promptDefaults:
			return join(key("↓", "read them all first"), no("don't"))
		case a.kind == promptLeftovers:
			return join(key("↓", "read them all first"), no("leave them running"))
		case a.kind == promptLeave:
			return join(key("↓", "read all of it first"), no("stay"))
		}
		return join(withBatch(all, key("↓", what), no("deny"), stop)...)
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
		if len(a.defaults) == 1 {
			return join(yes("add it"), no("don't"))
		}
		return join(yes("add them"), no("don't"))
	case a.kind == promptLeftovers:
		return join(yes("stop them"), no("leave them running"))
	case a.kind == promptLeave:
		return join(key("y", "leave"), no("stay"))
	case a.always != nil:
		return join(yes("add it and run"), key("p", "prefix entry"), no("back"), stop)
	case a.session:
		return join(key("Enter", "run it"), no("back"), stop)
	case a.batch:
		return join(yes(fmt.Sprintf("allow these %d", calls)), no(fmt.Sprintf("deny all %d", calls)), key("o", "one at a time"), stop)
	case a.isEdit():
		return join(withBatch(all, yes("apply it"), no("don't apply"), stop)...)
	case a.isRead():
		return join(yes("read it"), no("don't read"), stop)
	case a.isSearch():
		return join(yes("search"), no("don't search"), stop)
	}
	if a.isTool() {
		groups := [][]span{yes("call it")}
		if m.offersAlways() {
			groups = append(groups, key("a", "always allow this tool"))
		}
		return join(append(groups, no("don't call"), stop)...)
	}
	groups := [][]span{yes("run")}
	if m.offersAlways() {
		groups = append(groups, key("a", "always"))
	}
	if m.offersSession() {
		groups = append(groups, key("s", "session"))
	}
	return join(withBatch(all, append(groups, no("deny"), stop)...)...)
}

func withBatch(all []span, groups ...[]span) [][]span {
	if all == nil {
		return groups
	}
	last := len(groups) - 1
	return append(append(groups[:last:last], all), groups[last])
}

func repeatedAction(kind permission.ActionKind) string {
	switch kind {
	case permission.ActionEdit:
		return "an edit"
	case permission.ActionMCP:
		return "an MCP call"
	case permission.ActionExtension:
		return "an extension's tool call"
	}
	return "a command"
}
