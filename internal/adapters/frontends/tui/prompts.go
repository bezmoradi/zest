package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	toApprove    = "scroll to the end to approve"
	repaintPause = 80 * time.Millisecond

	scrollNoteRows = 1

	sessionAsk     = "Run this command now, and don't ask again for this exact command in this session?"
	stopAskingAsk  = "Stop asking about %s under autopilot, in every project?"
	turnedOnAgain  = "Turn it on again in `/permissions`."
	stopAskingHint = "don't ask about this again"

	repeatNote = "it repeats %s whose outcome is unknown, so it asks; check its effects first"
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
	return a.kind == promptApproval && !a.batch && !a.session && !a.stopping && !a.isEdit() && a.req.Offer.AlwaysAllow && (len(a.req.Shell.Words) > 0 || a.isTool())
}

func (m *model) offersSession() bool {
	a := m.approval
	return a.kind == promptApproval && !a.batch && !a.session && !a.stopping && !a.isEdit() && !a.isTool() && a.req.Offer.AllowSession && len(a.req.Shell.Words) > 0
}

func (m *model) offersStopAsking() bool {
	a := m.approval
	unnamed := a.isEdit() && a.req.Action.Edit.Path == ""
	return a.kind == promptApproval && !a.batch && !a.session && a.always == nil && !a.stopping && !unnamed && a.req.Offer.StopAsking != (asks.Kind{})
}

func (m *model) offersBatch() bool {
	a := m.approval
	return a.kind == promptApproval && !a.batch && !a.session && !a.stopping && a.always == nil && len(a.req.Batch) > 0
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
	if asker := m.approval.req.Agent; asker != "" && m.approval.kind == promptApproval {
		return "The " + m.askedWords(asker) + " asks: " + title
	}
	if m.building != nil && !m.approval.isLocal() {
		return m.whoAsks() + title
	}
	return title
}

func (m *model) whoAsks() string {
	a := m.approval
	switch {
	case a.kind == promptApproval:
		return "The main model asks: "
	case a.kind == promptQuestion && a.fromBuilder():
		return "For the builder: "
	case a.kind == promptQuestion && !a.question.FromModel():
		return "For the main model: "
	}
	return ""
}

func (m *model) promptTitleRows(bar string, inner int) []string {
	return barred(bar, wrapSpans(m.th.prose(m.promptTitle(), m.promptColor().Bold(true)), inner))
}

func (m *model) actionTitle() string {
	a := m.approval
	switch {
	case a.kind == promptRecovery && a.call.Agent == session.AgentBuilder:
		return "A builder's command from before the crash may still be running"
	case a.kind == promptRecovery && a.call.Agent == session.AgentOfUser:
		return "An agent's command from before the crash may still be running"
	case a.kind == promptRecovery && a.call.ParentCallID != "":
		return "A `/review` reviewer's command from before the crash may still be running"
	case a.kind == promptRecovery:
		return "A command from before the crash may still be running"
	case a.kind == promptLeftovers:
		return "Stop these commands a crashed session left running?"
	case a.kind == promptLeave:
		return a.leave.title
	case a.kind == promptQuestion:
		return "Question from " + m.askedWords(a.question.From())
	case a.batch:
		return fmt.Sprintf("Allow these %d calls?", len(a.req.Batch)+1)
	case a.always != nil:
		return "Always allow this command?"
	case a.session:
		return sessionAsk
	case a.stopping:
		return fmt.Sprintf(stopAskingAsk, a.req.Offer.StopAsking.Label())
	}
	return a.req.Action.AskTitle()
}

func (m *model) approvalBody() []bodyLine {
	th := m.th
	var out []bodyLine
	add := func(lead span, text string, style lipgloss.Style) {
		out = append(out, m.exactLines(lead, text, style)...)
	}
	words := func(lead span, parts ...span) {
		out = append(out, m.wordLines(lead, parts)...)
	}
	a := m.approval
	switch {
	case a.kind == promptQuestion:
		return m.questionBody()
	case a.kind == promptRecovery:
		m.addCommand(add, a.call.Action.Command)
	case a.kind == promptLeftovers:
		for _, l := range a.leftovers {
			add(span{"", th.plain}, m.revealExact(l.Command), th.command)
			add(span{"", th.plain}, fmt.Sprintf("process group %d, session %s", l.Launch.PGID, m.reveal(l.SessionID)), th.muted)
		}
	case a.kind == promptLeave:
		words(span{"", th.plain}, span{a.leave.means, th.plain})
	case a.batch:
		m.addBatch(add, words, a.batchCalls())
	case a.always != nil:
		entry := a.always.choices[a.always.index]
		add(span{"adds  ", th.muted}, m.revealLine(entry.Typed()), th.command)
		if means := entry.PrefixMeans(); means != "" {
			m.addPrefixMeans(add, words, "allows "+m.revealLine(means))
		}
		add(span{"to    ", th.muted}, m.revealLine(a.req.Offer.AllowlistPath), th.plain)
	case a.stopping:
		m.addStopAsking(words, a.req.Offer.StopAsking)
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
	case a.isHooksOnly():
		m.addAskedCall(add, a.req.Action)
	default:
		m.addCommand(add, a.req.Action.Command)
		m.addCommandInput(add, a.req.Action.Input)
		if trap := a.req.Shell.PathTrap; trap != "" {
			add(span{"PATH: ", th.warning}, m.reveal(trap), th.warning)
		}
		if a.req.Action.Background {
			words(span{"note: ", th.warning}, th.prose(permission.BackgroundLifetime+"; `/shells stop <id>` stops it sooner", th.warning)...)
		}
	}
	if a.stopping {
		return out
	}
	if a.kind == promptApproval && !a.batch && a.always == nil {
		m.addFlags(words, a.req.Flags())
	}
	if a.kind == promptApproval && a.req.Extension != "" {
		words(span{"", th.plain}, span{"asked by the extension " + m.escapeSymbols(m.revealLine(a.req.Extension)), th.warning})
	}
	if a.kind == promptApproval && !a.batch && a.always == nil && a.req.Reason != "" {
		words(span{"", th.plain}, m.reason(a.req.Reason)...)
	}
	return out
}

func (m *model) addStopAsking(words addWords, kind asks.Kind) {
	facts := []string{kind.About()}
	if kind == asks.ZestRules {
		facts = append(facts, modelChangesRules)
	}
	for _, fact := range append(facts, turnedOnAgain) {
		words(span{"", m.th.plain}, m.th.prose(fact, m.th.plain)...)
	}
}

func (m *model) reason(reason string) []span {
	own, named := permission.OwnWords(reason)
	if own == "" {
		return []span{{m.askedWords(named), m.th.muted}}
	}
	return append(m.th.prose(own, m.th.muted), span{m.askedWords(named), m.th.muted})
}

func (m *model) addPrefixMeans(add addLine, words addWords, means string) {
	lead := span{"", m.th.plain}
	covers, prefix, _ := strings.Cut(means, permission.PrefixCovers)
	if cellWidth(means) > m.width-2 {
		words(lead, span{covers + strings.TrimSpace(permission.PrefixCovers), m.th.plain})
		means = prefix
	}
	add(lead, means, m.th.plain)
}

type addWords = func(lead span, parts ...span)

func (m *model) wordLines(lead span, parts []span) []bodyLine {
	leadWidth := cellWidth(lead.text)
	indent := span{strings.Repeat(" ", leadWidth), m.th.plain}
	runs := make([]run, len(parts))
	for i, part := range parts {
		runs[i] = run{span: part}
	}
	rows := wrapRuns(runs, m.width-2-leadWidth)
	out := make([]bodyLine, 0, len(rows))
	for i, row := range rows {
		l := lead
		if i > 0 {
			l = indent
		}
		out = append(out, bodyLine{lead: l, parts: []span{{row, m.th.plain}}})
	}
	return out
}

func (m *model) exactLines(lead span, text string, style lipgloss.Style) []bodyLine {
	return m.exactLinesIn(m.width-2, lead, text, style)
}

func (m *model) exactLinesIn(inner int, lead span, text string, style lipgloss.Style) []bodyLine {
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
		m.oneCellMarks(marks)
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

func (m *model) addCommandInput(add addLine, input permission.CommandInput) {
	if !input.Given() {
		return
	}
	lead := span{"input ", m.th.muted}
	addLines := func(text string) {
		for line := range strings.SplitSeq(m.revealExact(text), "\n") {
			add(lead, permission.MarkTabs(line), m.th.plain)
			lead = span{"      ", m.th.plain}
		}
	}
	addLines(input.Head)
	if left := input.NotShown(); left != "" {
		add(span{"", m.th.plain}, left, m.th.muted)
		addLines(input.Tail)
	}
}

func (m *model) addBatch(add addLine, words addWords, calls []permission.ApprovalRequest) {
	th := m.th
	for i, call := range calls {
		what := "command"
		if call.Action.Kind == permission.ActionEdit {
			what = "edit"
		}
		add(span{"", th.plain}, fmt.Sprintf("call %d of %d%s%s", i+1, len(calls), separator, what), th.muted)
		m.addBatchCall(add, words, call)
		m.addFlags(words, call.Flags())
		if call.Reason != "" {
			words(span{"", th.plain}, m.reason(call.Reason)...)
		}
	}
}

func (m *model) addFlags(words addWords, flags []string) {
	for _, line := range flags {
		words(span{glyphHook + " ", m.th.warning}, span{m.askedWords(line), m.th.warning})
	}
}

func (m *model) addBatchCall(add addLine, words addWords, call permission.ApprovalRequest) {
	th := m.th
	if call.Action.Kind == permission.ActionEdit {
		m.addEdit(add, call.Action.Edit)
		return
	}
	m.addCommand(add, call.Action.Command)
	if trap := call.Shell.PathTrap; trap != "" {
		add(span{"PATH: ", th.warning}, m.reveal(trap), th.warning)
	}
	if hints := call.Shell.Hints; len(hints) > 0 {
		texts := make([]string, len(hints))
		for j, h := range hints {
			texts[j] = string(h)
		}
		words(span{"note: ", th.warning}, span{strings.Join(texts, separator), th.warning})
	}
}

func (a *pendingApproval) isHooksOnly() bool {
	return a.kind == promptApproval && !a.batch && a.req.Action.OnlyHooksAsk()
}

func (m *model) addAskedCall(add addLine, action permission.Action) {
	call, text := action.AskedCall()
	m.addCall(add, readCall, m.revealLine(call))
	if text == "" {
		return
	}
	for line := range strings.SplitSeq(m.revealExact(text), "\n") {
		add(span{"  ", m.th.plain}, permission.MarkTabs(line), m.th.plain)
	}
}

func (m *model) addPlace(add addLine, glyph, path, where, target string) {
	th := m.th
	lead := span{glyph + " ", th.command.Bold(true)}
	if cellWidth(path+separator+where) <= m.width-4 {
		add(lead, path+separator+where, th.plain)
	} else {
		add(lead, path, th.plain)
		add(span{"  ", th.plain}, strings.TrimLeft(separator, " ")+where, th.plain)
	}
	if target != "" {
		add(span{"  ", th.plain}, "leads to "+m.revealLine(target), th.warning)
	}
}

func (m *model) addEdit(add func(span, string, lipgloss.Style), change permission.EditChange) {
	th := m.th
	path := m.revealLine(change.Path)
	if path == "" {
		path = "(no path)"
	}
	m.addPlace(add, glyphEdit, path, change.Location.Describe(), change.Target)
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
	for _, line := range m.diffLines(change.Diff, change.Path) {
		add(none, line.text, line.style)
	}
}

func (m *model) diffLines(diff, path string) []span {
	th := m.th
	lines := permission.ShortenLongLines(permission.MarkDiffSpacing(strings.Split(strings.TrimSuffix(m.escapeMarks(m.escapeSymbols(m.cfg.Sanitizer.RevealDiff(diff, path))), "\n"), "\n")))
	out := make([]span, 0, len(lines))
	for _, line := range lines {
		style := th.plain
		switch {
		case strings.HasPrefix(line, "@@"):
			style = th.accent
		case strings.HasPrefix(line, permission.NotShownMark):
			style = th.muted
		case strings.HasPrefix(line, "+"):
			style = th.success
		case strings.HasPrefix(line, "-"):
			style = th.removed
		}
		out = append(out, span{line, style})
	}
	return out
}

func (m *model) promptExtras(bar string, inner int) []string {
	rows := m.promptFacts(bar, inner)
	if waiting := m.session.Questions.Waiting(); waiting > 0 && !m.approval.isLocal() {
		rows = append(rows, barred(bar, wrapSpans([]span{{agentdomain.CountOf(waiting, "more question", "more questions") + " waiting", m.th.muted}}, inner))...)
	}
	return append(rows, barred(bar, m.textRows(inner))...)
}

func (m *model) promptFacts(bar string, inner int) []string {
	a := m.approval
	th := m.th
	switch {
	case a.kind == promptRecovery:
		return m.recoveryInfo(bar, inner)
	case a.kind == promptQuestion:
		return barred(bar, wrapSpans([]span{{m.askedWords(a.question.AllowsNothing()), th.muted}}, inner))
	case a.kind == promptLeftovers, a.kind == promptLeave, a.always != nil, a.stopping:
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
	if a.req.Action.Kind == permission.ActionCommand {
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

func inMargin(parts []span, width int) []string {
	return barred(sideMargin, wrapSpans(parts, width-len(sideMargin)))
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
	bar := m.promptColor().Render(approvalRule) + " "
	inner := m.width - 2
	title := m.promptTitleRows(bar, inner)
	visible, total, tooSmall := m.approvalWindow()
	if tooSmall {
		way := "press N"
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
		notes := []string{keys, at + separator + keysScroll, at}
		if a.kind == promptQuestion && a.rows() > 1 {
			notes = []string{at + separator + keysPages, at}
		}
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
		if m.enterMayMislead() {
			return key("Y", what)
		}
		return []span{{"Y", keyStyle}, {" or ", textStyle}, {"Enter", keyStyle}, {" " + what, textStyle}}
	}
	no := func(what string) []span {
		return []span{{"N", keyStyle}, {" or ", textStyle}, {"Esc", keyStyle}, {" " + what, textStyle}}
	}
	stop := m.stopHint(key)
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
		all = key("B", fmt.Sprintf("all %d", calls))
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
		case a.stopping:
			return join(key("↓", "read all of it first"), no("back"), stop)
		case a.batch:
			return join(key("↓", fmt.Sprintf("read all %d first", calls)), no(fmt.Sprintf("deny all %d", calls)), key("O", "one at a time"), stop)
		case a.isEdit():
			return join(withBatch(all, key("↓", what), no("don't apply"), stop)...)
		case a.isRead():
			return join(key("↓", "see the whole request first"), no("don't read"), stop)
		case a.isSearch():
			return join(key("↓", "see the whole request first"), no("don't search"), stop)
		case a.isHooksOnly():
			return join(key("↓", "see the whole request first"), no("deny"), stop)
		case a.kind == promptLeftovers:
			return join(key("↓", "read them all first"), no("leave them running"))
		case a.kind == promptLeave:
			return join(key("↓", "read all of it first"), no("stay"))
		}
		return join(withBatch(all, key("↓", what), no("deny"), stop)...)
	}
	switch {
	case a.kind == promptRecovery:
		groups := [][]span{key("W", "wait for it")}
		if a.call.Identity == execSame {
			groups = append(groups, key("T", "terminate it"))
		}
		groups = append(groups, key("C", "carry on, outcome unknown"), key("Ctrl+C", "don't resume"))
		return join(groups...)
	case a.kind == promptLeftovers:
		return join(yes("stop them"), no("leave them running"))
	case a.kind == promptLeave:
		return join(key("Y", a.leave.yes), no("stay"))
	case a.always != nil:
		return join(yes("add it and run"), key("P", "prefix entry"), no("back"), stop)
	case a.session:
		return join(key("Enter", "run it"), no("back"), stop)
	case a.stopping:
		return join(yes("stop asking and "+a.allows()), no("back"), stop)
	case a.batch:
		return join(yes(fmt.Sprintf("allow these %d", calls)), no(fmt.Sprintf("deny all %d", calls)), key("O", "one at a time"), stop)
	}
	groups := [][]span{yes(a.allows())}
	if m.offersAlways() {
		groups = append(groups, key("A", a.alwaysHint()))
	}
	if m.offersSession() {
		groups = append(groups, key("S", "session"))
	}
	if m.offersStopAsking() {
		groups = append(groups, key("D", stopAskingHint))
	}
	return join(withBatch(all, append(groups, no(a.denies()), stop)...)...)
}

func (m *model) stopHint(key func(k, what string) []span) []span {
	if m.builderAtWork() {
		return []span{{m.stopDoes().says(), m.th.muted}}
	}
	return key("Ctrl+C", "stop")
}

func (a *pendingApproval) allowsWhat() string {
	if what := a.allows(); what != "run" {
		return what
	}
	return "run it"
}

func (a *pendingApproval) allows() string {
	switch {
	case a.isEdit():
		return "apply it"
	case a.isTool():
		return "call it"
	case a.isRead():
		return "read it"
	case a.isSearch():
		return "search"
	case a.isHooksOnly():
		return "allow it"
	}
	return "run"
}

func (a *pendingApproval) denies() string {
	switch {
	case a.isEdit():
		return "don't apply"
	case a.isTool():
		return "don't call"
	case a.isRead():
		return "don't read"
	case a.isSearch():
		return "don't search"
	}
	return "deny"
}

func (a *pendingApproval) alwaysHint() string {
	if a.isTool() {
		return "always allow this tool"
	}
	return "always"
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
