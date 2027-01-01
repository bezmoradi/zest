package tui

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	letterPause = 400 * time.Millisecond
	lateLetter  = 100 * time.Millisecond
	freshDraft  = 10 * time.Second
)

var newsFromOutside = []agentdomain.EventKind{
	agentdomain.EventTextDelta, agentdomain.EventAssistantText, agentdomain.EventUsage, agentdomain.EventDecision, agentdomain.EventActionResult,
}

type letterMsg struct {
	gen    int
	due    time.Time
	waited bool
}

func (m *model) openPrompt(p *pendingApproval) tea.Cmd {
	flushed := m.flushTyped()
	if m.approval != nil {
		m.leaveRoom()
	}
	m.showPrompt(p)
	return flushed
}

func (a *pendingApproval) isLocal() bool {
	switch a.kind {
	case promptLeftovers, promptLeave:
		return true
	case promptApproval, promptRecovery, promptQuestion:
	}
	return false
}

func (a *pendingApproval) fromBuilder() bool {
	switch a.kind {
	case promptApproval:
		return a.req.Agent == agentdomain.BuilderAgent
	case promptQuestion:
		return a.question.Agent == agentdomain.BuilderAgent
	case promptRecovery, promptLeftovers, promptLeave:
	}
	return false
}

func (m *model) mayAsk(a *pendingApproval) bool {
	if m.quitting || m.quitAfterRun {
		return false
	}
	return m.run != nil || a.fromBuilder() && m.builderAtWork()
}

func (m *model) builderAsks() bool {
	return m.approval != nil && m.approval.fromBuilder() && m.builderAtWork()
}

func (m *model) enterMayMislead() bool {
	a := m.approval
	return m.building != nil && a.kind == promptApproval && a.always == nil && !a.session && !a.stopping && !a.batch
}

func (m *model) tellAtPrompt(text string) tea.Cmd {
	m.approval.told = true
	return m.setHint(text, true)
}

func (m *model) leaveRoom() {
	waiting := m.approval
	unread := waiting.unread()
	waiting.held, waiting.stray = nil, ""
	m.leftTyping = waiting.texting
	m.approval, m.setAside = nil, slices.Insert(m.setAside, 0, waiting)
	m.returnUnread(unread)
}

func (a *pendingApproval) unread() string {
	if a.held == nil || a.scrollsBy(strokeOf(*a.held)) {
		return a.stray
	}
	return a.stray + a.held.Text
}

func (m *model) returnUnread(text string) {
	if text != "" && !m.quitting {
		m.input.Focus()
		m.insertTyped(text)
		m.lastTyped = time.Now()
	}
}

func (m *model) showPrompt(p *pendingApproval) {
	m.closeOtherScreen()
	p.quiet = time.Now()
	p.scroll, p.scrolled = 0, false
	p.draft = strings.TrimSpace(m.input.Value()) != ""
	p.texting = p.draft && (m.leftTyping || m.draftIsFresh())
	m.leftTyping = false
	m.approval = p
	m.markApprovalSeen()
	if p.texting {
		m.input.Focus()
	} else {
		m.input.Blur()
	}
}

func (m *model) draftIsFresh() bool {
	if m.building != nil {
		return true
	}
	waitedFrom := time.Now()
	if m.run != nil && !m.run.lastNews.IsZero() {
		waitedFrom = m.run.lastNews
	}
	return waitedFrom.Sub(m.lastTyped) < freshDraft
}

func (m *model) noteNews(kind agentdomain.EventKind) {
	if m.run != nil && slices.Contains(newsFromOutside, kind) {
		m.run.lastNews = time.Now()
	}
}

func (m *model) noteEdit(before string) {
	if m.input.Value() != before {
		m.lastTyped = time.Now()
	}
}

func printable(k tea.KeyPressMsg) bool {
	return k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModMeta|tea.ModSuper|tea.ModHyper) == 0
}

func (a *pendingApproval) answerKeys() string {
	switch {
	case a.kind == promptRecovery:
		return "wtc"
	case a.kind == promptQuestion:
		return a.choiceKeys()
	case a.kind == promptLeftovers, a.kind == promptLeave:
		return "yn"
	case a.always != nil:
		return "ynp"
	case a.session:
		return "n"
	case a.stopping:
		return "yn"
	case a.batch:
		return "yno"
	case a.isEdit():
		return "ynbd"
	}
	return "ynasbd"
}

func (a *pendingApproval) answers(stroke string) bool {
	return len(stroke) == 1 && strings.Contains(a.answerKeys(), stroke)
}

func (a *pendingApproval) scrollsBy(stroke string) bool {
	return a.kind != promptQuestion && (stroke == "j" || stroke == "k" || stroke == "space")
}

func (a *pendingApproval) repeats(stroke string) bool {
	return a.scrollsBy(stroke) || a.always != nil && stroke == "p"
}

func (m *model) promptLetter(stroke string, k tea.KeyPressMsg) tea.Cmd {
	a := m.approval
	var repeated tea.Cmd
	if held := a.held; held != nil {
		a.held = nil
		switch before := strokeOf(*held); {
		case before == "space" && !a.scrollsBy(before), before != stroke && before != "space", before == stroke && !a.repeats(stroke):
			return m.takeTyped(held.Text + k.Text)
		case before == stroke && !a.scrollsBy(stroke):
			repeated = m.promptAction(stroke)
		}
	}
	pause := letterPause
	switch {
	case utf8.RuneCountInString(k.Text) > 1:
		return m.takeTyped(k.Text)
	case a.scrollsBy(stroke):
		m.scrollKey(stroke)
	case !a.answers(stroke):
		pause = keyGuard
	}
	a.heldDoes = m.letterDoes(k)
	a.held = &k
	m.letterGen++
	return tea.Batch(repeated, m.letterDue(m.arrived.Add(pause), false))
}

func (m *model) letterDue(due time.Time, waited bool) tea.Cmd {
	next := letterMsg{gen: m.letterGen, due: due, waited: waited}
	return tea.Tick(max(time.Until(due), typedFlush), func(time.Time) tea.Msg { return next })
}

func (m *model) heldKeys() []span {
	a := m.approval
	if a.held == nil || a.heldDoes == "" {
		return nil
	}
	th := m.th
	return []span{{strings.ToUpper(a.held.Text), th.strong}, {": " + a.heldDoes, th.muted}, {separator, th.rule}, {"Enter", th.strong}, {" does it now", th.muted}}
}

func (m *model) letterDoes(k tea.KeyPressMsg) string {
	a := m.approval
	letter := strokeOf(k)
	if !a.answers(letter) {
		return ""
	}
	if a.kind == promptQuestion {
		return "chooses it"
	}
	if letter == "n" {
		return m.heldNo()
	}
	if !m.mayApprove() {
		return m.heldElsewhere(letter)
	}
	switch {
	case a.kind == promptRecovery:
		return heldRecovery(letter, a.call.Identity == execSame)
	case letter == "y":
		return m.heldYes()
	case letter == "a" && m.offersAlways() && a.isTool():
		return "always allows this tool"
	case letter == "a" && m.offersAlways():
		return "shows what to always allow"
	case letter == "s" && m.offersSession():
		return "says what it allows"
	case letter == "d" && m.offersStopAsking():
		return "says what stops asking"
	}
	return m.heldElsewhere(letter)
}

func (m *model) heldElsewhere(letter string) string {
	a := m.approval
	switch {
	case letter == "p" && a.always != nil:
		return "shows another entry"
	case letter == "o" && a.batch:
		return "goes one at a time"
	case letter == "b" && m.offersBatch():
		return "shows all of them"
	}
	return ""
}

func (m *model) heldNo() string {
	a := m.approval
	switch {
	case a.kind == promptLeftovers:
		return "leaves them running"
	case a.kind == promptLeave:
		return a.leave.heldNo
	case a.always != nil, a.session, a.stopping:
		return "goes back"
	case a.batch:
		return "denies all of them"
	}
	return "denies it"
}

func (m *model) heldYes() string {
	a := m.approval
	switch {
	case a.kind == promptLeftovers:
		return "stops them"
	case a.kind == promptLeave:
		return a.leave.heldYes
	case a.always != nil:
		return "adds it and runs"
	case a.stopping:
		return "stops asking and allows it"
	case a.batch && !m.batchPathsKnown():
		return ""
	case a.batch:
		return "allows all of them"
	case a.isEdit() && a.req.Action.Edit.Path == "":
		return ""
	case a.isEdit():
		return "applies it"
	case a.isTool():
		return "calls it"
	case a.isRead():
		return "reads it"
	case a.isSearch():
		return "searches"
	case a.isHooksOnly():
		return "allows it"
	}
	return "runs it"
}

func heldRecovery(letter string, mayTerminate bool) string {
	switch {
	case letter == "w":
		return "waits for it"
	case letter == "t" && mayTerminate:
		return "terminates it"
	case letter == "c":
		return "carries on"
	}
	return ""
}

func (m *model) onLetter(msg letterMsg) tea.Cmd {
	if m.approval == nil || m.approval.held == nil || msg.gen != m.letterGen {
		return nil
	}
	if m.typedInput.typesBefore(msg.due) {
		return m.letterDue(msg.due, msg.waited)
	}
	if !msg.waited && time.Since(msg.due) > lateLetter {
		return m.letterDue(time.Now().Add(lateLetter), true)
	}
	return m.answerHeld()
}

func (m *model) answerHeld() tea.Cmd {
	a := m.approval
	stroke := strokeOf(*a.held)
	a.held = nil
	if a.heldDoes == "" {
		return nil
	}
	return m.promptAction(stroke)
}

func (m *model) takeTyped(text string) tea.Cmd {
	if a := m.approval; strings.TrimSpace(m.input.Value()+a.stray+text) == "" {
		a.stray = ""
		m.dropBlankText()
		return nil
	}
	return m.takeText(text)
}

func (m *model) takeText(text string) tea.Cmd {
	a := m.approval
	if !a.texting {
		a.texting = true
		a.sent = false
		m.clearHint()
		m.input.Focus()
	}
	cmd := m.editInput(tea.PasteMsg{Content: a.stray + text})
	a.stray = ""
	m.markApprovalSeen()
	return cmd
}

func (m *model) textAtPrompt() tea.Cmd {
	a := m.approval
	if a == nil || a.texting {
		return nil
	}
	typed := ""
	if a.held != nil {
		typed = a.held.Text
		a.held = nil
	}
	if a.mayAnswer(typed) {
		typed = ""
	}
	if a.mayAnswer(a.stray) {
		a.stray = ""
	}
	return m.takeText(typed)
}

func (a *pendingApproval) mayAnswer(typed string) bool {
	stroke := strings.ToLower(typed)
	if stroke == " " {
		stroke = "space"
	}
	return a.answers(stroke) || a.scrollsBy(stroke)
}

func (m *model) pasteAtPrompt(msg tea.PasteMsg) tea.Cmd {
	if m.pasteAnswer(msg.Content) {
		return nil
	}
	if strings.TrimSpace(m.input.Value()+msg.Content) == "" {
		m.approval.held = nil
		m.dropBlankText()
		return nil
	}
	texted := m.textAtPrompt()
	pasted := m.takePaste(msg)
	m.dropBlankText()
	m.markApprovalSeen()
	return tea.Batch(texted, pasted)
}

func (m *model) pasteAnswer(pasted string) bool {
	a := m.approval
	text := strings.TrimRight(pasted, "\r\n")
	if text == "" || !a.takesWords() || a.texting || time.Since(a.quiet) < keyGuard || strings.ContainsFunc(text, unicode.IsControl) || len(a.typed)+len(text) > agentdomain.MaxAnswerBytes {
		return false
	}
	m.typeAnswer(text)
	a.viewed = time.Now()
	return true
}

func (m *model) withdrawPrompt() {
	unread := m.approval.unread()
	m.returnUnread(unread)
	m.closeApproval()
}

func (m *model) backToAnswers() {
	m.approval.texting = false
	m.approval.draft = strings.TrimSpace(m.input.Value()) != ""
	m.approval.quiet = time.Now()
	m.input.Blur()
	m.markApprovalSeen()
}

func (m *model) sendText(queue bool) tea.Cmd {
	if !m.takesText() {
		m.backToAnswers()
		return nil
	}
	cmd := m.submit(queue)
	if m.run == nil || strings.TrimSpace(m.input.Value()) == "" {
		m.approval.sent = true
		m.backToAnswers()
		m.approval.draft = false
	}
	return cmd
}

func (m *model) takesText() bool {
	return m.run != nil || m.opening != nil || m.building != nil
}

func (m *model) textKey(stroke string, k tea.KeyPressMsg) tea.Cmd {
	switch stroke {
	case "esc":
		m.backToAnswers()
		return nil
	case "enter":
		if cmd, done := m.enterBreaksLine(); done {
			return cmd
		}
		return m.sendText(false)
	case "alt+enter":
		return m.sendText(true)
	case "up", "down", "pgup", "pgdown":
		m.scrollKey(stroke)
		return nil
	case "tab", "shift+tab", "ctrl+v":
		return nil
	}
	var cmd tea.Cmd
	if !m.deletes(stroke) {
		cmd = m.editInput(k)
	}
	m.dropBlankText()
	return cmd
}

func (m *model) dropBlankText() {
	if strings.TrimSpace(m.input.Value()) == "" {
		m.input.Reset()
		m.backToAnswers()
	}
}

func (m *model) lastLine(width int) string {
	text := strings.TrimSpace(m.typedText())
	above := strings.LastIndex(text, "\n")
	line := m.prose(text[above+1:])
	if above >= 0 {
		line = ellipsis + line
	}
	if over := cellWidth(line) - width; over > 0 {
		line = cellTruncateLeft(line, over+1, ellipsis)
	}
	return line
}

func (m *model) textRows(inner int) []string {
	a := m.approval
	th := m.th
	var rows []string
	if a.texting || a.draft {
		const lead = "your text: "
		last := m.lastLine(inner - cellWidth(lead))
		rows = append(rows, fit(spans(span{lead, th.muted}, span{last, th.plain}), inner))
		if own, ok := m.ownCommand(); ok {
			rows = append(rows, wrapSpans(th.prose(own.Label(), th.warning), inner)...)
		}
	}
	if a.sent {
		for _, q := range m.steering {
			rows = append(rows, m.waitingInPrompt(forThisTaskRow, q, inner))
		}
		for _, q := range m.queued {
			rows = append(rows, m.waitingInPrompt(queuedRow, q, inner))
		}
	}
	if (a.texting || a.sent || a.told) && m.hint != "" {
		rows = append(rows, wrapSpans(th.prose(m.hint, th.warning), inner)...)
	}
	return rows
}
