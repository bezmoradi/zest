package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	frameChrome        = 1
	approvalChrome     = 1
	leastRowsForUsage  = 12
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
		lines := m.inFixedColors(func() []string {
			return m.withRowUnder(append([]string{""}, m.approvalLines(m.approvalRoom())...))
		})
		v.SetContent(strings.Join(lines, "\n"))
		return v
	}
	if m.detail != nil {
		v.SetContent(strings.Join(m.detailLines(), "\n"))
		return v
	}
	if m.panel != nil {
		draw := func() []string { return m.withRowUnder(append([]string{""}, m.panelLines()...)) }
		if m.panel.asksTrust() {
			v.SetContent(strings.Join(m.inFixedColors(draw), "\n"))
			return v
		}
		v.SetContent(strings.Join(draw(), "\n"))
		return v
	}
	bottom, inputAt := m.bottomLines()
	poll := m.pollLine()
	room := m.frameRows() - len(bottom) - len(poll) - 1
	if m.messagesWait() {
		room--
	}
	var top []string
	if m.live != nil {
		top = m.liveLines(room)
	}
	lines := []string{""}
	lines = append(lines, top...)
	lines = append(lines, poll...)
	if m.messagesWait() && len(lines) > 1 && room >= len(top) {
		lines = append(lines, "")
	}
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
		if m.works() || m.opening != nil {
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
		return m.answerLines(false, lines[len(lines)-max(room, 0):])
	}
	return m.answerLines(first, lines)
}

func (m *model) renderLive(text string, shown *liveRender) []string {
	src := strings.Split(expandTabs(closeOpenMarks(text)), "\n")
	blocks, starts := parseBlocksAt(src)
	width := m.answerWidth()
	if len(shown.settled) > len(blocks) {
		shown.settled = nil
	}
	for i := len(shown.settled); i+1 < len(blocks) && starts[i+1] < len(src)-1; i++ {
		shown.settled = append(shown.settled, blocks[i].render(m.look, width))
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
		lines = append(lines, b.render(m.look, width)...)
	}
	return lines
}

func (m *model) frameRows() int {
	if m.blankAbove {
		return m.height
	}
	return m.height - 1
}

func (m *model) approvalRoom() int {
	return m.frameRows() - approvalChrome - m.rowsUnderCount()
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
	status := append(m.hintLines(), m.activityLines()...)
	lines := append(m.waitingLines(m.frameRows()-frameChrome-m.rowsAroundCount()-len(m.pollLine())-len(status)-len(m.ownCommandLines())-m.input.Height()-m.leastListRows()), status...)
	lines = append(lines, m.ownCommandLines()...)
	texts := m.itemTexts()
	lines = append(lines, m.linesOf(m.rowsShown().Above, texts)...)
	inputAt := len(lines)
	lines = append(lines, strings.Split(m.inputView(), "\n")...)
	if items := m.menuItems(); len(items) > 0 {
		lines = append(lines, m.menuLines(items, m.frameRows()-len(lines)-1-m.rowsBelowCount())...)
	} else if items := m.fileItems(); len(items) > 0 {
		lines = append(lines, m.fileLines(items, m.frameRows()-len(lines)-1-m.rowsBelowCount())...)
	} else if items := m.wordItems(); len(items) > 0 {
		lines = append(lines, m.suggestionLines(items, m.frameRows()-len(lines)-1-m.rowsBelowCount())...)
	} else {
		lines = append(lines, m.noFileLines(m.frameRows()-len(lines)-1-m.rowsBelowCount())...)
	}
	lines = append(lines, m.linesOf(m.rowsShown().Below, texts)...)
	return lines, inputAt
}

func (m *model) leastListRows() int {
	switch {
	case len(m.menuItems()) > 0:
		return minCommandListRows
	case m.fileListOpen(), len(m.wordItems()) > 0:
		return minFileListRows
	}
	return 0
}

func (m *model) fitInput() {
	rows := m.frameRows() - frameChrome - m.rowsAroundCount() - len(m.pollLine()) - len(m.activityLines()) - len(m.hintLines()) - len(m.ownCommandLines())
	if m.messagesWait() {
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
	if m.hintWarn {
		return warningLines(m.th, m.width, m.hint)
	}
	return m.hintRows(m.hint)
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
	frame := m.activityDots()
	if m.run == nil {
		return m.openingLines(frame)
	}
	if m.run.stopping {
		return m.stoppingLines(frame, m.stoppingText())
	}
	label, joint := m.run.label, " "
	switch {
	case m.run.awaitsSnapshot:
		label = "taking the first undo snapshot"
	case len(m.run.hooks) > 0:
		label = "running " + m.reveal(m.run.hooks[0].String())
	case m.run.helpers > 0:
		label, joint = agentdomain.HelpersWaitingNotice(m.run.helpers), separator
	}
	if notice, slow := m.run.reading.Notice(time.Now()); slow {
		label, joint = notice, separator
	}
	if notice, waiting := m.run.waiting.Notice(time.Now()); waiting {
		label, joint = notice, separator
	}
	return m.workingLines(frame, label, joint, elapsedSince(m.run.started))
}

func (m *model) stoppingText() string {
	if !m.builderAtWork() {
		return "stopping"
	}
	if does := m.stopDoes(); does == quitsAtOnce {
		return stoppingAnswer + separator + does.says()
	}
	return stoppingAnswer
}

const unlabeledRun = ""

func (m *model) readOnlyLabel() placedItem {
	if !m.readOnly {
		return placed(nil)
	}
	return modeLabel(m.th.fixed().accentRegular, screen.Form{Text: readOnlyText})
}

func (m *model) autopilotLabel() placedItem {
	style := m.th.warning
	if m.readOnly {
		style = m.th.fixed().muted
	}
	switch {
	case !m.autopilotOn:
		return placed(nil)
	case m.cfg.NoLimits() && !m.readOnly:
		return modeLabel(style, screen.Form{Name: screen.NoLimits, Text: autopilotOnText + noLimitsText}, screen.Form{Text: autopilotOnText})
	}
	return modeLabel(style, screen.Form{Text: autopilotOnText})
}

func modeLabel(style lipgloss.Style, forms ...screen.Form) placedItem {
	label := placed(forms)
	label.label = &style
	return label
}

func (m *model) drawnLine(l screen.Line, texts map[string]screen.ShortText) string {
	line := m.place(l, texts)
	left, center, right := len(l.Left), len(l.Center), len(l.Right)
	free := func() int {
		return m.width - widthOnLine(line.width(0, left), line.width(left, center), line.width(left+center, right))
	}
	line.giveWay(l.GivesWay, free, m.width)
	return lineTexts{
		left:   line.spans(0, left, m.th.onLine),
		center: line.spans(left, center, m.th.onLine),
		right:  line.spans(left+center, right, m.th.onLine),
	}.drawn(m.th, m.width, l.Rule)
}

func (m *model) linesOf(rows []screen.Line, texts map[string]screen.ShortText) []string {
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, m.drawnLine(row, texts))
	}
	return lines
}

func (m *model) windowIsLow() bool {
	return m.frameRows() < leastRowsForUsage
}

func (m *model) rowsNow() screen.Rows {
	if m.windowIsLow() {
		return m.layout.Low
	}
	return m.layout.Rows
}

func (m *model) rowsShown() screen.Rows {
	rows, texts := m.rowsNow(), m.itemTexts()
	empty := func(l screen.Line) bool {
		return !l.Rule && !slices.ContainsFunc(l.Names(), func(name string) bool {
			return name == screen.ReadOnly || name == screen.Autopilot || len(texts[name].Forms) > 0
		})
	}
	return screen.Rows{Above: slices.DeleteFunc(slices.Clone(rows.Above), empty), Below: slices.DeleteFunc(slices.Clone(rows.Below), empty)}
}

func (m *model) rowsBelowCount() int {
	return len(m.rowsShown().Below)
}

func (m *model) rowsAroundCount() int {
	return len(m.rowsShown().Above) + m.rowsBelowCount()
}

const execSame = "same"

func (m *model) openingLines(frame string) []string {
	o := m.opening
	if o.stopping {
		return m.stoppingLines(frame, "stopping")
	}
	label := "opening the session"
	switch {
	case o.waiting != "":
		label = o.waiting
	case o.purpose == openReload:
		label = "reloading"
	case o.purpose == openApply:
		label = "applying what you changed"
	}
	return m.workingLines(frame, label, " ", elapsedSince(o.started))
}
