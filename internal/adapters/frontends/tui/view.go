package tui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	frameChrome        = 4
	minCommandListRows = 1
)

var frames = []string{"•··", "••·", "•••", "·••", "··•", "···"}

func (m *model) drawsLater() bool {
	return len(m.typed) > 0 || len(m.waiting.keys) > m.waiting.scrolled ||
		m.onlyWords && time.Since(m.shownAt) < liveRedraw || m.nextKeyWaits()
}

func (m *model) nextKeyWaits() bool {
	return m.ready && !m.away && m.typing() && m.typedInput.keyWaits()
}

func (m *model) View() tea.View {
	if m.shownView != nil && m.drawsLater() {
		return *m.shownView
	}
	v := m.view()
	if rest, blank := strings.CutPrefix(v.Content, "\n"); m.blankAbove && blank {
		v.Content = rest
		if v.Cursor != nil {
			v.Cursor.Y--
		}
	}
	v.Content = m.plain(v.Content)
	m.shownView, m.shownAt = &v, time.Now()
	return v
}

func (m *model) shownRows() int {
	if m.shownView == nil {
		return 0
	}
	return strings.Count(m.shownView.Content, "\n") + 1
}

func (m *model) view() tea.View {
	v := tea.View{ReportFocus: m.cfg.Notify.on()}
	if m.quitting || m.away || !m.ready {
		return v
	}
	if m.narrowWidth > 0 {
		v.SetContent(fit(tooNarrow, m.narrowWidth))
		return v
	}
	if m.approval != nil {
		bottom := m.approvalBottom()
		lines := append([]string{""}, m.approvalLines(m.approvalRoom())...)
		lines = append(lines, bottom...)
		v.SetContent(strings.Join(lines, "\n"))
		return v
	}
	if m.detail != nil {
		v.SetContent(strings.Join(m.detailLines(), "\n"))
		return v
	}
	if m.panel != nil {
		lines := append([]string{""}, m.panelLines()...)
		lines = append(lines, m.approvalBottom()...)
		v.SetContent(strings.Join(lines, "\n"))
		return v
	}
	bottom, inputAt := m.bottomLines()
	poll := m.pollLine()
	var top []string
	if m.live != nil {
		top = m.liveLines(m.frameRows() - len(bottom) - len(poll) - 1)
	}
	lines := []string{""}
	lines = append(lines, top...)
	lines = append(lines, poll...)
	above := len(lines) + inputAt
	lines = append(lines, bottom...)
	c := m.input.Cursor()
	if over := len(lines) - m.frameRows(); over > 0 {
		typedAt := above
		if c != nil {
			typedAt += c.Y
		}
		hidden := min(over, typedAt)
		lines = lines[hidden:][:max(m.frameRows(), 1)]
		above -= hidden
	}
	v.SetContent(strings.Join(lines, "\n"))
	if c != nil && m.focus.shows() && !m.picking {
		c.Y += above
		if m.run != nil || m.opening != nil {
			m.cursor.style(c)
		}
		v.Cursor = c
	}
	return v
}

func (m *model) liveLines(room int) []string {
	if room < 1 {
		return nil
	}
	text := strings.Trim(m.live.text.String()[m.live.done:], "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	shown := &m.live.shown
	grown := shown.bytes != m.live.text.Len()
	if shown.lines == nil || shown.width != m.width || grown && time.Since(shown.at) >= liveRedraw {
		if shown.width != m.width {
			shown.settled = nil
		}
		shown.lines = m.renderLive(text, shown)
		shown.bytes, shown.width, shown.at = m.live.text.Len(), m.width, time.Now()
	}
	lines := shown.lines
	first := m.live.doneBlocks == 0
	if first && opensIndented(lines) {
		room--
	}
	if len(lines) > room {
		return m.answerGutter(false, lines[len(lines)-max(room, 0):])
	}
	return m.answerGutter(first, lines)
}

func (m *model) renderLive(text string, shown *liveRender) []string {
	src := strings.Split(expandTabs(closeOpenMarks(text)), "\n")
	blocks, starts := parseBlocksAt(src)
	width := max(m.width-2, 1)
	if len(shown.settled) > len(blocks) {
		shown.settled = nil
	}
	for i := len(shown.settled); i+1 < len(blocks) && starts[i+1] < len(src)-1; i++ {
		shown.settled = append(shown.settled, blocks[i].render(m.th, width))
	}
	var lines []string
	for i, rows := range shown.settled {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, rows...)
	}
	rest := blocks[len(shown.settled):]
	for i, b := range rest {
		if i > 0 || len(shown.settled) > 0 {
			lines = append(lines, "")
		}
		if t, ok := b.(*tableBlock); ok && i == len(rest)-1 && !strings.HasSuffix(text, "\n") && len(t.lines) > 2 {
			b = &tableBlock{lines: t.lines[:len(t.lines)-1]}
		}
		lines = append(lines, b.render(m.th, width)...)
	}
	return lines
}

func (m *model) approvalBottom() []string {
	rule := m.th.rule.Render(strings.Repeat(ruleChar, max(m.width, 1)))
	return []string{rule, m.statusLine(false)}
}

func (m *model) frameRows() int {
	if m.blankAbove {
		return m.height
	}
	return m.height - 1
}

func (m *model) approvalRoom() int {
	return m.frameRows() - len(m.approvalBottom()) - 1
}

func (m *model) recoveryInfo(bar string, inner int) []string {
	th := m.th
	call := m.approval.call
	identity := "Zest checked that it is the same process"
	if call.Identity != execSame {
		identity = "Zest can't confirm it is the same process: its leader is gone or was started at another time, so it won't terminate it"
	}
	lines := barred(bar, wrapSpans([]span{{"process group ", th.muted}, {fmt.Sprintf("%d", call.Launch.PGID), th.plain}, {separator + "Zest stopped while it ran, so its result wasn't recorded", th.muted}}, inner))
	return append(lines, barred(bar, wrapSpans([]span{{identity, th.muted}}, inner))...)
}

func (m *model) bottomLines() ([]string, int) {
	lines := append(m.activityLines(), m.hintLines()...)
	lines = append(lines, m.waitingLines(m.frameRows()-frameChrome-len(m.pollLine())-len(lines)-m.input.Height()-m.leastListRows())...)
	rule := m.th.rule.Render(strings.Repeat(ruleChar, max(m.width, 1)))
	lines = append(lines, rule)
	inputAt := len(lines)
	lines = append(lines, strings.Split(m.inputView(), "\n")...)
	if items := m.menuItems(); len(items) > 0 {
		lines = append(lines, m.menuLines(items, m.frameRows()-len(lines)-3)...)
	} else if items := m.fileItems(); len(items) > 0 {
		lines = append(lines, m.fileLines(items, m.frameRows()-len(lines)-3)...)
	} else {
		lines = append(lines, m.noFileLines(m.frameRows()-len(lines)-3)...)
	}
	lines = append(lines, rule, m.statusLine(m.run != nil))
	return lines, inputAt
}

func (m *model) leastListRows() int {
	switch {
	case len(m.menuItems()) > 0 && m.run != nil:
		return minCommandListRows + 1
	case len(m.menuItems()) > 0:
		return minCommandListRows
	case m.fileListOpen():
		return minFileListRows
	}
	return 0
}

func (m *model) fitInput() {
	rows := m.frameRows() - frameChrome - len(m.pollLine()) - len(m.activityLines()) - len(m.hintLines())
	if len(m.steering)+len(m.queued) > 0 {
		rows--
	}
	rows -= m.leastListRows()
	rows = min(max(rows, 1), inputMaxHeight)
	if rows == m.input.MaxHeight {
		return
	}
	m.input.MaxHeight = rows
	m.input.SetWidth(m.width)
}

func (m *model) keepCursorInView() {
	if len(m.typed) > 0 || m.nextKeyWaits() {
		return
	}
	cursor := m.input.Cursor()
	if cursor == nil || cursor.Y < m.input.Height() {
		return
	}
	m.input.View()
	m.input.SetHeight(m.input.Height())
}

func (m *model) hintLines() []string {
	if m.hint == "" {
		return nil
	}
	style := m.th.muted
	lead := span{"  ", m.th.plain}
	if m.hintWarn {
		style = m.th.warning
		lead = span{glyphNotice + " ", m.th.warning.Bold(true)}
	}
	return gutter(lead, "  ", wrapLines(m.hint, m.width-2), style)
}

func (m *model) activityLines() []string {
	switch {
	case m.run != nil && (m.run.label == reviewLabel || m.run.label == agentLabel):
		return m.reviewLines(m.activityDots())
	case m.run != nil || m.opening != nil:
		return m.runLines()
	}
	return nil
}

func (m *model) activityDots() string {
	return sideMargin + frames[m.frame%len(frames)]
}

func (m *model) runLines() []string {
	th := m.th
	frame := m.activityDots()
	if m.run == nil {
		return m.openingLines(frame)
	}
	if m.run.stopping {
		return []string{spans(span{frame + " ", th.warning}, span{"stopping", th.warning})}
	}
	label := runLabelText(m.run.label)
	switch {
	case m.run.awaitsSnapshot:
		label = "taking the first undo snapshot "
	case len(m.run.hooks) > 0:
		label = "running " + m.reveal(m.run.hooks[0].String()) + " "
	}
	if notice, waiting := m.run.waiting.Notice(time.Now()); waiting {
		label = notice + separator
	}
	return m.workingRows(frame, label, m.run.started)
}

func (m *model) workingRows(frame, label string, started time.Time) []string {
	th := m.th
	lead := frame + " "
	indent := strings.Repeat(" ", cellWidth(lead))
	rows := wrapSpans([]span{
		{label, th.plain},
		{elapsedSince(started), th.muted},
		{separator, th.rule},
		{"Ctrl+C to stop", th.muted},
	}, m.width-cellWidth(lead))
	for i := range rows {
		if i == 0 {
			rows[i] = th.accent.Render(lead) + rows[i]
			continue
		}
		rows[i] = indent + rows[i]
	}
	return rows
}

const unlabeledRun = ""

func runLabelText(label string) string {
	if label == unlabeledRun {
		return ""
	}
	return label + " "
}

const (
	autopilotOnText  = "autopilot on"
	autopilotOffText = "autopilot off"
	autopilotOffKey  = " (Shift+Tab to turn off)"
	autopilotOnKey   = " (Shift+Tab to turn on)"
	defaultEffort    = " (default)"
	hintGap          = 2
	sideMargin       = "  "
)

type statusLeft struct {
	runKeys, autopilot, key bool
}

func (m *model) statusLine(runKeys bool) string {
	th := m.th
	info := m.session.Info
	sep := span{separator, th.rule}
	name := m.friendlyModel(info.Model)
	if m.next != "" {
		name += " → " + m.friendlyModel(m.next)
	}
	cost := m.costItem()
	root := m.reveal(m.folderLabel(info.Root))
	fill, fillOn := m.contextFlag()
	shells := m.shellsItem()
	named := name
	effort := m.chosenEffort()
	if effort != "" {
		named += " (" + effort + ")"
	}
	right := cellWidth(named) + cellWidth(separator) + len(sideMargin)
	if cost != "" {
		right += cellWidth(separator) + cellWidth(cost)
	}
	if fillOn {
		right += cellWidth(separator) + cellWidth(fill.text)
	}
	if shells != "" {
		right += cellWidth(separator) + cellWidth(shells)
	}
	if effort == "" && len(m.cfg.EffortLevels(cmp.Or(m.next, info.Model))) > 0 {
		everything := leftWidth(m.statusLeftItems(statusLeft{autopilot: true, key: true})) + right + cellWidth(defaultEffort) + cellWidth(root)
		if m.width >= everything {
			named += defaultEffort
			right += cellWidth(defaultEffort)
		}
	}
	left := m.statusLeft(runKeys, right, cellWidth(root))
	if m.picking && m.approval == nil {
		left = []span{{firstFitting(reviewPickKeys, m.width-2*len(sideMargin)), th.accentRegular}}
	}
	for len(left) > 1 && leftWidth(left) > m.width {
		left = left[1:]
	}
	leftSpans := []span{{sideMargin, th.plain}}
	for i, item := range left {
		if i > 0 {
			leftSpans = append(leftSpans, sep)
		}
		leftSpans = append(leftSpans, item)
	}
	room := m.width - leftWidth(left)
	folder := span{folderWithin(root, room-right), th.muted}
	items := []span{{named, th.model}, folder, fill, {shells, th.plain}, {cost, th.muted}}
	for _, drop := range []int{statusShells, statusFill, statusCost} {
		if statusWidth(items) > room {
			items[drop].text = ""
		}
	}
	for _, shorter := range []string{name, ""} {
		if statusWidth(items) > room {
			items[statusModel].text = shorter
		}
	}
	var parts []span
	for _, item := range items {
		if item.text == "" {
			continue
		}
		if len(parts) > 0 {
			parts = append(parts, sep)
		}
		parts = append(parts, item)
	}
	rightText := spans(append(parts, span{sideMargin, th.plain})...)
	leftText := spans(leftSpans...)
	return leftText + strings.Repeat(" ", max(m.width-cellWidth(leftText)-cellWidth(rightText), 0)) + rightText
}

func (m *model) chosenEffort() string {
	return m.reveal(m.cfg.Effort.Effort())
}

const (
	statusModel = iota
	statusFolder
	statusFill
	statusShells
	statusCost
)

func statusWidth(items []span) int {
	width := len(sideMargin)
	shown := 0
	for _, item := range items {
		if item.text == "" {
			continue
		}
		if shown > 0 {
			width += cellWidth(separator)
		}
		width += cellWidth(item.text)
		shown++
	}
	return width
}

const shortFolderWidth = 12

func (m *model) statusLeft(runKeys bool, right, root int) []span {
	last := statusLeft{autopilot: m.autopilotOn}
	choices := []statusLeft{
		{runKeys: runKeys, autopilot: true, key: true},
		{runKeys: runKeys, autopilot: true},
		{autopilot: true},
	}
	if m.run != nil {
		steer := statusLeft{runKeys: true, autopilot: m.autopilotOn}
		choices = []statusLeft{choices[0], choices[1], steer}
		if items, ok := m.firstFit(choices, right+root); ok {
			return items
		}
		if items, ok := m.firstFit([]statusLeft{steer}, right+min(root, shortFolderWidth)); ok {
			return items
		}
		return m.statusLeftItems(last)
	}
	if items, ok := m.firstFit(choices, right+root); ok {
		return items
	}
	return m.statusLeftItems(last)
}

func (m *model) firstFit(choices []statusLeft, rest int) ([]span, bool) {
	for _, c := range choices {
		if items := m.statusLeftItems(c); m.width >= leftWidth(items)+rest {
			return items, true
		}
	}
	return nil, false
}

func (m *model) statusLeftItems(c statusLeft) []span {
	th := m.th
	var items []span
	if c.runKeys {
		hint := queueKeysHint
		if m.steerable() {
			hint = steerKeysHint
		}
		items = append(items, span{hint, th.muted})
	}
	if m.readOnly {
		items = append(items, span{readOnlyText, th.accentRegular})
	}
	if m.keepsDraft() {
		items = append(items, span{draftKeptText, th.accentRegular})
	}
	if !c.autopilot {
		return items
	}
	text, key, style := autopilotOffText, autopilotOnKey, th.muted
	if m.autopilotOn {
		text, key, style = autopilotOnText, autopilotOffKey, th.warning
	}
	if m.readOnly {
		style = th.muted
	}
	if c.key && (m.autopilotOn || !m.cfg.RootHoldsHome) {
		text += key
	}
	return append(items, span{text, style})
}

func leftWidth(items []span) int {
	if len(items) == 0 {
		return len(sideMargin)
	}
	width := len(sideMargin) + hintGap + (len(items)-1)*cellWidth(separator)
	for _, item := range items {
		width += cellWidth(item.text)
	}
	return width
}

func (m *model) contextFlag() (span, bool) {
	fill, warn := m.contextStatus()
	if fill == "" {
		return span{}, false
	}
	if warn {
		return span{fill, m.th.warning}, true
	}
	return span{fill, m.th.muted}, true
}

func (m *model) costItem() string {
	if m.opening != nil || m.cfg.CostUnseen {
		return m.cfg.Plan.Name
	}
	limit := m.cfg.MaxRunCostMicroUSD
	if m.run == nil || limit <= 0 {
		return agentdomain.FormatRoundedDollars(m.usage.CostMicroUSD)
	}
	return "run " + agentdomain.FormatRoundedDollars(m.usage.CostMicroUSD-m.run.startCostMicroUSD) + " of " + conversation.FormatDollars(limit)
}

const execSame = "same"

func (m *model) openingLines(frame string) []string {
	th := m.th
	o := m.opening
	if o.stopping {
		return []string{spans(span{frame + " ", th.warning}, span{"stopping", th.warning})}
	}
	label := "opening the session"
	if o.waiting != "" {
		label = o.waiting
	}
	return m.workingRows(frame, label+" ", o.started)
}
