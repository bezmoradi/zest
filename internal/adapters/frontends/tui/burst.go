package tui

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	burstGap      = 20 * time.Millisecond
	longTextShown = 250 * time.Millisecond
)

type keyAt struct {
	key tea.KeyPressMsg
	at  time.Time
}

type waitingKeys struct {
	keys     []keyAt
	scrolled int
	ticking  bool
	taken    time.Time
	behind   []heldMsg
}

type waitedMsg struct{}

type typedBurst struct {
	on bool
	at time.Time
}

func (m *model) typing() bool {
	return m.approval == nil && m.panel == nil && m.detail == nil && !m.picking && !m.quitting
}

func burstText(k tea.KeyPressMsg) (string, bool) {
	switch strokeOf(k) {
	case "enter":
		return "\r", true
	case "ctrl+j":
		return "\n", true
	case "tab":
		return "\t", true
	}
	return k.Text, k.Text != "" && k.Mod&^tea.ModShift == 0
}

func (m *model) typesOrOpens(k tea.KeyPressMsg) (string, bool) {
	text, types := burstText(k)
	return text, types || m.isShortcut(k)
}

func (w waitingKeys) last() time.Time {
	return w.keys[len(w.keys)-1].at
}

func (m *model) keysComeBefore(end time.Time) bool {
	return m.arrived.Before(end) || m.typedInput.typesBefore(end)
}

func (m *model) inBurst() bool {
	return m.burst.on && m.arrived.Sub(m.burst.at) < burstGap
}

func (m *model) gather(msg tea.Msg) (tea.Cmd, bool) {
	k, key := msg.(tea.KeyPressMsg)
	switch {
	case key && m.spillEnds():
		flushed := m.flushTyped()
		m.spill = ""
		return tea.Batch(flushed, m.update(msg)), true
	case key:
		return m.gatherKey(k)
	case len(m.waiting.keys) == 0 || m.quitting || actsAtOnce(msg):
		return nil, false
	case len(m.waiting.behind) == 0 && !settlesKeys(msg):
		return nil, false
	case !typedByUser(msg) && m.keysComeBefore(m.waiting.last().Add(burstGap)):
		m.waiting.behind = append(m.waiting.behind, heldMsg{msg: msg, at: m.arrived})
		return nil, true
	}
	return m.settleThen(msg), true
}

func settlesKeys(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.PasteMsg, clipboardMsg, letterMsg, sessionMsg, suspendMsg, leftoversMsg,
		approvalMsg, questionMsg, choiceMsg, approvalGoneMsg, questionGoneMsg, choiceGoneMsg,
		runDoneMsg, compactDoneMsg, reviewDoneMsg, agentDoneMsg, ownCommandDoneMsg:
		return true
	}
	return false
}

func actsAtOnce(msg tea.Msg) bool {
	switch msg.(type) {
	case waitedMsg, contextDoneMsg, graceMsg, awayMsg, handledMsg, tea.WindowSizeMsg:
		return true
	}
	return false
}

func (m *model) settleThen(msg tea.Msg) tea.Cmd {
	settled := m.settleKeys(msg)
	came := m.releaseBehind()
	return tea.Batch(settled, came, m.update(msg))
}

func (m *model) releaseBehind() tea.Cmd {
	if len(m.waiting.keys) > 0 && !m.quitting {
		return nil
	}
	behind, now := m.waiting.behind, m.arrived
	m.waiting.behind = nil
	cmds := make([]tea.Cmd, 0, len(behind))
	for _, b := range behind {
		m.arrived = b.at
		cmds = append(cmds, m.update(b.msg))
	}
	m.arrived = now
	return tea.Batch(cmds...)
}

func (m *model) spillEnds() bool {
	return m.spill != "" && m.arrived.Sub(m.pasted) >= keyGuard
}

func (m *model) gatherKey(k tea.KeyPressMsg) (tea.Cmd, bool) {
	text, types := m.typesOrOpens(k)
	atPrompt := m.approval != nil && !m.quitting
	switch {
	case m.followsWaiting(k):
		waiting := m.waitWith(k)
		if atPrompt || text == "\r" || text == "\t" {
			return waiting, true
		}
		return tea.Batch(waiting, m.typeWaiting()), true
	case atPrompt && !types && strokeOf(k) != "ctrl+c" && m.comesRightBehind():
		m.waiting.behind = append(m.waiting.behind, heldMsg{msg: k, at: m.arrived})
		return nil, true
	case len(m.waiting.keys) > 0:
		return m.settleThen(k), true
	case !types || !atPrompt && !m.typing():
		return nil, false
	case !atPrompt && text != "\r" && m.inBurst():
		return m.typeBurst(text, m.arrived), true
	case atPrompt || text == "" || text == "\r" || text == "\t" || text == "\n" && m.inputFull():
		return m.waitWith(k), true
	case text == "\n" && m.actionOf(k) != screen.NewLine:
		if m.arrived.Sub(m.burst.at) < burstGap {
			return m.typeBurst(text, m.arrived), true
		}
		return m.waitWith(k), true
	case text == "\n":
		cmd := m.onKey(k)
		m.burst = typedBurst{on: true, at: m.arrived}
		return cmd, true
	}
	return nil, false
}

func (m *model) followsWaiting(k tea.KeyPressMsg) bool {
	_, types := m.typesOrOpens(k)
	return types && m.comesRightBehind()
}

func (m *model) comesRightBehind() bool {
	return len(m.waiting.keys) > 0 && m.arrived.Sub(m.waiting.last()) < burstGap
}

func (m *model) addsToBurst(k tea.KeyPressMsg) bool {
	_, types := m.typesOrOpens(k)
	if len(m.waiting.behind) > 0 || m.spillEnds() || m.approval == nil && m.pictures != 0 {
		return false
	}
	return m.followsWaiting(k) || types && len(m.waiting.keys) == 0 && m.typing() && m.inBurst()
}

func (m *model) waitWith(k tea.KeyPressMsg) tea.Cmd {
	m.waiting.keys = append(m.waiting.keys, keyAt{key: k, at: m.arrived})
	scrolled := m.scrollWaiting()
	if m.waiting.ticking {
		return scrolled
	}
	return tea.Batch(scrolled, m.waitLater())
}

func (m *model) waitLater() tea.Cmd {
	m.waiting.ticking = true
	return tea.Tick(burstGap, func(time.Time) tea.Msg { return waitedMsg{} })
}

func (m *model) onWaited() tea.Cmd {
	m.waiting.ticking = false
	if len(m.waiting.keys) == 0 || m.quitting {
		return nil
	}
	if !m.moreKeysCome() {
		return m.settleKeys(waitedMsg{})
	}
	typed := m.typeKnownText()
	return tea.Batch(typed, m.waitLater())
}

func (m *model) moreKeysCome() bool {
	return len(m.waiting.keys) > 0 && !m.quitting && m.keysComeBefore(m.waiting.last().Add(burstGap))
}

func (m *model) waitsOn(msg tea.Msg) bool {
	_, waited := msg.(waitedMsg)
	return waited && m.moreKeysCome() && time.Since(m.waiting.taken) < longTextShown
}

func (m *model) moreTextComes(msg tea.Msg) bool {
	if _, ticked := msg.(typedMsg); !ticked {
		return false
	}
	m.flushing = false
	return len(m.typed) > 0 && m.burst.on && m.keysComeBefore(m.burst.at.Add(burstGap))
}

func (m *model) textFollowsWaiting(next tea.Msg) bool {
	switch next.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		if m.approval == nil {
			return false
		}
	}
	return m.typedInput.typesBefore(m.waiting.last().Add(burstGap))
}

func (m *model) settleKeys(next tea.Msg) tea.Cmd {
	if len(m.waiting.keys) == 0 {
		return nil
	}
	more := m.textFollowsWaiting(next)
	if m.approval == nil && (more || len(m.waiting.keys) > 1) {
		return m.typeWaiting()
	}
	if m.approval != nil && (more || m.waitingIsText()) {
		return m.waitingToPrompt()
	}
	pressed, now := m.waiting.keys[m.waiting.scrolled:], m.arrived
	m.waiting.keys, m.waiting.scrolled = nil, 0
	var cmds []tea.Cmd
	for _, p := range pressed {
		m.arrived = p.at
		cmd, held := m.hold(p.key)
		if !held {
			cmd = m.onKey(p.key)
		}
		cmds = append(cmds, cmd)
	}
	m.arrived = now
	return tea.Batch(cmds...)
}

func (m *model) waitingIsText() bool {
	return m.waiting.scrolled == 0 && (len(m.waiting.keys) > 1 || m.waitingJoinsText())
}

func (m *model) waitingJoinsText() bool {
	return m.waiting.keys[0].at.Sub(m.burst.at) < burstGap
}

func (m *model) scrollWaiting() tea.Cmd {
	a, keys := m.approval, m.waiting.keys
	if a == nil || len(keys) < 2 || m.waiting.scrolled == 0 && len(keys) > 2 {
		return nil
	}
	first, stroke := keys[0], strokeOf(keys[0].key)
	if strokeOf(keys[len(keys)-1].key) != stroke {
		if m.waiting.scrolled > 0 {
			m.waiting.scrolled, a.held = 0, nil
		}
		return nil
	}
	if !a.scrollsBy(stroke) || a.texting || first.at.Sub(a.quiet) < keyGuard || m.waitingJoinsText() {
		return nil
	}
	var cmds []tea.Cmd
	for _, k := range keys[m.waiting.scrolled:] {
		cmds = append(cmds, m.onKey(k.key))
	}
	m.waiting.scrolled = len(keys)
	return tea.Batch(cmds...)
}

func (m *model) takeWaiting(count int) (string, time.Time) {
	var text strings.Builder
	for _, k := range m.waiting.keys[:count] {
		typed, _ := burstText(k.key)
		text.WriteString(typed)
	}
	at := m.waiting.keys[count-1].at
	m.waiting.keys, m.waiting.scrolled, m.waiting.taken = slices.Clone(m.waiting.keys[count:]), 0, time.Now()
	return unixLineEndings(text.String()), at
}

func (m *model) inputEmpty() bool {
	return m.input.LineCount() == 1 && m.input.Length() == 0
}

func (m *model) typeWaiting() tea.Cmd {
	if !m.waitingJoinsText() {
		m.pasteHead = ""
	}
	text, at := m.takeWaiting(len(m.waiting.keys))
	if m.inputEmpty() && len(m.typed) == 0 {
		text = strings.TrimLeft(text, "\n")
	}
	return m.typeBurst(text, at)
}

func (m *model) typeBurst(text string, at time.Time) tea.Cmd {
	m.burst = typedBurst{on: true, at: at}
	m.pasted = at
	if text == "" {
		return nil
	}
	return m.bufferTyped(text)
}

func (m *model) typeKnownText() tea.Cmd {
	a, known := m.approval, len(m.waiting.keys)
	if a == nil || !m.waitingIsText() || a.takesWords() && !a.texting {
		return nil
	}
	if strokeOf(m.waiting.keys[known-1].key) == "enter" {
		known--
	}
	if known == 0 {
		return nil
	}
	return m.textToPrompt(m.takeWaiting(known))
}

func (m *model) waitingToPrompt() tea.Cmd {
	if m.waiting.scrolled > 0 {
		m.approval.held = nil
	}
	return m.textToPrompt(m.takeWaiting(len(m.waiting.keys)))
}

func (m *model) textToPrompt(text string, at time.Time) tea.Cmd {
	a := m.approval
	if held := a.held; held != nil {
		a.held = nil
		if stroke := strokeOf(*held); stroke != "space" || !a.scrollsBy(stroke) {
			text = held.Text + text
		}
	}
	m.burst = typedBurst{on: true, at: at}
	m.pasted = at
	if m.pasteAnswer(text) {
		return nil
	}
	if m.input.Value() == "" && a.stray == "" {
		if last, ok := keyAfterSpaces(text); ok && !a.texting {
			m.dropBlankText()
			a.stray = last
			return nil
		}
		text = strings.TrimLeft(text, "\n")
	}
	return m.takeTyped(text)
}

func keyAfterSpaces(text string) (string, bool) {
	last := strings.TrimLeft(text, " ")
	return last, len(text)-len(last) > 1 && utf8.RuneCountInString(last) == 1 && strings.TrimSpace(last) != ""
}
