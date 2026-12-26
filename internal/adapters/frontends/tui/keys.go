package tui

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	hintRunActive        = "a run is in progress: wait for it, or press Ctrl+C to stop it; your text stays in the input"
	hintQuit             = "press Ctrl+C again to quit"
	hintSameConversation = "the conversation goes on; /new starts a new one"
	hintStarting         = "a session is opening: wait for it, or press Ctrl+C to stop it"
	hintSendOnOpen       = "a session is opening: this is sent once it opens, or press Ctrl+C to stop it"
	hintInputFull        = "the input is full at 10,000 lines: send it, or paste the rest, which becomes a chip"
	hintQuitOnOpen       = "a session is opening: Zest quits once it opens, or press Ctrl+C to stop it"
)

func (m *model) onKey(k tea.KeyPressMsg) tea.Cmd {
	if m.quitting {
		return nil
	}
	if m.typeable(k) {
		return m.bufferKey(k.Text)
	}
	if k.Text != "" {
		m.lengthenPaste()
	}
	flushed := m.flushTyped()
	cmd := m.handleKey(k)
	if m.input.Value() == "" {
		m.forgetRecalled()
	}
	return tea.Batch(flushed, cmd)
}

func (m *model) typeable(k tea.KeyPressMsg) bool {
	return k.Text != "" && (k.Text != "/" || m.hasText()) && k.Mod&^tea.ModShift == 0 && m.approval == nil && m.panel == nil && m.detail == nil && !m.picking
}

func (m *model) hasText() bool {
	return strings.TrimSpace(m.input.Value()+string(m.typed)) != ""
}

func (m *model) lengthenPaste() {
	if m.arrived.Sub(m.pasted) < burstGap {
		m.pasted = m.arrived
	}
}

func (m *model) bufferKey(text string) tea.Cmd {
	if m.arrived.Sub(m.burst.at) >= burstGap {
		m.pasteHead = ""
	}
	return m.bufferTyped(text)
}

func (m *model) bufferTyped(text string) tea.Cmd {
	m.lengthenPaste()
	m.burst = typedBurst{on: m.inBurst(), at: m.arrived}
	m.quitArm = time.Time{}
	if m.hint == hintQuit {
		m.clearHint()
	}
	first := len(m.typed) == 0
	m.typed = append(m.typed, text...)
	m.lastTyped = time.Now()
	if !first {
		return nil
	}
	return flushLater()
}

func flushLater() tea.Cmd {
	return tea.Tick(typedFlush, func(time.Time) tea.Msg { return typedMsg{} })
}

func (m *model) flushTyped() tea.Cmd {
	if len(m.typed) == 0 {
		return nil
	}
	text := string(m.typed)
	m.typed = m.typed[:0]
	if !m.fits(text) {
		text = m.takePasteHead() + text
	}
	cmd := m.editInput(tea.PasteMsg{Content: text})
	m.pasteHead += text
	if strings.Contains(text, "\n") {
		m.pasteHead = ""
	}
	return cmd
}

func (m *model) editInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.PasteMsg:
		m.insertTyped(msg.Content)
	case tea.KeyPressMsg:
		if slices.Contains(m.input.KeyMap.InsertNewline.Keys(), msg.String()) {
			cmd = m.breakLine()
			break
		}
		cmd = m.updateInput(msg)
	}
	if m.input.Value() != m.menuClosed {
		m.menuClosed = ""
	}
	if m.input.Value() != m.at.closed {
		m.at.closed = ""
	}
	return tea.Batch(cmd, m.listFiles())
}

func (m *model) handleKey(k tea.KeyPressMsg) tea.Cmd {
	if k.Keystroke() == "ctrl+z" {
		return m.suspend()
	}
	if m.approval != nil {
		return m.approvalKey(k)
	}
	if m.panel != nil {
		return m.panelKey(k)
	}
	stroke := k.Keystroke()
	if m.detail != nil {
		return m.detailKey(stroke)
	}
	if stroke == "ctrl+o" {
		return m.openDetail()
	}
	if m.picking {
		return m.pickKey(stroke)
	}
	if stroke != "ctrl+c" {
		m.quitArm = time.Time{}
	}
	if m.isShortcut(k) {
		return m.openCommands()
	}
	if items := m.menuItems(); len(items) > 0 {
		if cmd, done := m.menuKey(stroke, items); done {
			return cmd
		}
	}
	if items := m.fileItems(); len(items) > 0 {
		if stroke == "enter" {
			if cmd, done := m.enterBreaksLine(); done {
				return cmd
			}
		}
		if m.fileKey(stroke, items) {
			return m.listFiles()
		}
	}
	if stroke == "tab" && m.takeSuggestion() {
		return nil
	}
	switch stroke {
	case "ctrl+c":
		return m.interrupt()
	case "esc":
		return m.escape()
	case "ctrl+d":
		if m.run == nil && m.input.Value() == "" {
			if m.undoing != "" {
				return m.setHint(m.undoing, true)
			}
			if m.opening != nil {
				if m.opening.purpose == openFork {
					return m.setHint(hintStarting, true)
				}
				m.opening.then = stroke
				return m.setHint(hintQuitOnOpen, true)
			}
			return m.quit(agentdomain.ExitSuccess)
		}
	case "enter":
		if cmd, done := m.enterBreaksLine(); done {
			return cmd
		}
		return m.submit(false)
	case "alt+enter":
		return m.submit(true)
	case "ctrl+v":
		return m.readClipboard()
	case "tab":
		if m.canPick() {
			m.startPicking()
			return nil
		}
	case "shift+tab":
		if m.opening == nil && m.ready && len(m.menuItems()) == 0 {
			m.toggleAutopilot()
		}
		return nil
	case "up":
		if len(m.queued) > 0 && m.input.Value() == "" {
			return m.takeBack()
		}
		if m.onFirstRow() {
			if cmd, ok := m.recall(true); ok {
				return cmd
			}
		}
	case "down":
		if m.onLastRow() {
			if cmd, ok := m.recall(false); ok {
				return cmd
			}
		}
	}
	if m.deletes(stroke) {
		return nil
	}
	if m.hint == hintQuit {
		m.clearHint()
	}
	if k.Text == "/" && m.input.Value() != "" && strings.TrimSpace(m.input.Value()) == "" {
		m.input.Reset()
	}
	return m.editInput(k)
}

func erasesBack(stroke string) bool {
	return stroke == "backspace" || stroke == "shift+backspace" || stroke == "ctrl+h"
}

func (m *model) deletes(stroke string) bool {
	switch stroke {
	case "backspace", "shift+backspace", "ctrl+h":
		return m.deleteUnit(true)
	case "delete", "ctrl+d":
		return m.deleteUnit(false)
	case "ctrl+w", "alt+backspace", "ctrl+backspace":
		return m.deleteWord(true)
	case "alt+delete", "alt+d", "ctrl+delete":
		return m.deleteWord(false)
	case "alt+u", "alt+l", "alt+c", "ctrl+t":
		return m.changesUnit(stroke)
	case "ctrl+u":
		m.leaveChip(true)
	case "ctrl+k":
		m.leaveChip(false)
	}
	return false
}

func (m *model) enterBreaksLine() (tea.Cmd, bool) {
	if m.endsInBackslash() {
		if m.inputFull() {
			return m.setHint(hintInputFull, true), true
		}
		m.input.ClearSelection()
		m.updateInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
		return m.breakLine(), true
	}
	if m.arrived.Sub(m.pasted) >= keyGuard {
		return nil, false
	}
	return m.breakLine(), true
}

func (m *model) inputFull() bool {
	return m.input.LineCount() >= inputMaxLines
}

func (m *model) breakLine() tea.Cmd {
	m.input.DeleteSelection()
	if m.inputFull() {
		return m.setHint(hintInputFull, true)
	}
	m.updateInput(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	return nil
}

func (m *model) endsInBackslash() bool {
	lines := strings.Split(m.input.Value(), "\n")
	row, col := m.input.Line(), m.input.Column()
	if row >= len(lines) {
		return false
	}
	line := []rune(lines[row])
	return col >= 1 && col == len(line) && line[col-1] == '\\'
}

func (m *model) isStopping() bool {
	return m.run != nil && m.run.stopping || m.opening != nil && m.opening.stopping
}

func (m *model) interrupt() tea.Cmd {
	if m.undoing != "" {
		return m.stopUndoWork()
	}
	if m.opening != nil {
		if m.opening.stopping {
			return m.quit(agentdomain.ExitInterrupted)
		}
		m.clearHint()
		m.stopOpening()
		return nil
	}
	if m.run != nil {
		if m.run.stopping {
			m.cfg.Kill()
			m.run.cancel()
			m.commitInterrupted()
			m.commitEnd(agentdomain.RunEnd{Reason: agentdomain.EndCancelled})
			return m.quit(agentdomain.ExitInterrupted)
		}
		m.clearHint()
		m.stopRun()
		return nil
	}
	if m.input.Value() != "" {
		m.quitArm = time.Time{}
		m.clearHint()
		return m.clearDraft()
	}
	if !m.quitArm.IsZero() && time.Since(m.quitArm) <= quitWindow {
		return m.quit(agentdomain.ExitSuccess)
	}
	m.quitArm = time.Now()
	m.hint = hintQuit
	m.hintWarn = true
	m.hintGen++
	gen := m.hintGen
	return tea.Tick(quitWindow, func(time.Time) tea.Msg { return hintMsg{gen: gen} })
}

var commandsDuringRun = []string{permissionsCommandName, promptsCommandName}

var duringRunLines = func() []string {
	atOnce := append(slices.Clone(commandsDuringRun), queueCommandName)
	except := ", except " + conversation.JoinAnd(atOnce)
	return []string{"available when the model finishes" + except, "after this run" + except, "now: " + strings.Join(atOnce, ", "), "after this run"}
}()

func commandLine(line string) bool {
	if line == exitWord || line == quitWord {
		return true
	}
	word := strings.Fields(line)[0]
	return strings.HasPrefix(word, "/") && !strings.Contains(word[1:], "/")
}

func (m *model) noteHiddenKey(typed, sent string) {
	if typed != sent {
		m.commitNotice(agentdomain.KeyInPromptNotice)
	}
}

func (m *model) submit(queue bool) tea.Cmd {
	return m.readPictures(m.pathsToSend(), func() tea.Cmd { return nil }, func(named pictures) tea.Cmd { return m.send(queue, named) })
}

func (m *model) pathsToSend() []string {
	if m.run == nil && (m.undoing != "" || m.opening != nil || !m.ready) {
		return nil
	}
	text, message := queueMessage(m.typedText())
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || (!message && commandLine(trimmed) && !m.skillCommand(trimmed)) {
		return nil
	}
	return m.promptPaths(text)
}

func (m *model) send(queue bool, named pictures) tea.Cmd {
	text, message := queueMessage(m.typedText())
	if message {
		if strings.TrimSpace(text) == "" {
			return m.showQueueUsage()
		}
		queue = true
	}
	typed := m.expandPastes(text)
	raw := text
	text, full := m.cfg.HideKeys(text), m.cfg.HideKeys(typed)
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	slash, loaded := !message && commandLine(trimmed) && !m.skillCommand(trimmed), m.loaded
	if m.run != nil {
		if slash && slices.Contains(commandsDuringRun, strings.Fields(trimmed)[0]) {
			m.emptyInput()
			m.noteHiddenKey(typed, full)
			return m.sendCommand(trimmed, full, loaded)
		}
		if slash {
			return m.setHint(hintRunActive, true)
		}
		if att, ok := m.collect(raw, named); ok {
			m.noteHiddenKey(typed, full)
			if queue || commandLine(trimmed) || !m.steer(text, full, att) {
				m.queuePrompt(text, full, att)
			}
		}
		return nil
	}
	if m.undoing != "" {
		return m.setHint(m.undoing, true)
	}
	if m.opening != nil {
		if m.opening.purpose == openFork {
			return m.setHint(hintStarting, true)
		}
		m.opening.then = "enter"
		if queue {
			m.opening.then = "alt+enter"
		}
		return m.setHint(hintSendOnOpen, true)
	}
	if !m.ready {
		return nil
	}
	var att attached
	if !slash {
		var ok bool
		if att, ok = m.collect(raw, named); !ok {
			return nil
		}
	}
	if !slash && m.session.Runner != nil {
		if err := m.session.Runner.CanSend(agentdomain.Prompt{Text: full, Images: att.images}); err != nil {
			m.commitError(m.sanitize(err.Error()))
			return nil
		}
	}
	m.emptyInput()
	m.menuClosed = ""
	m.clearHint()
	m.noteHiddenKey(typed, full)
	if slash {
		return m.sendCommand(trimmed, full, loaded)
	}
	return m.startRun(text, full, att)
}

func (m *model) sendCommand(line, expanded string, loaded *loadedPrompt) tea.Cmd {
	m.remember(strings.TrimSpace(expanded))
	m.loaded = loaded
	return m.slash(line, expanded)
}

func (m *model) onApproval(msg approvalMsg) tea.Cmd {
	if m.approval != nil && !m.approval.isLocal() {
		m.answer(permission.ChoiceDeny)
	}
	if m.run == nil || m.quitting || m.quitAfterRun {
		msg.reply <- permission.Answer{Choice: permission.ChoiceDeny}
		return nil
	}
	if msg.req.Notice != "" {
		m.commitWarning(m.sanitize(msg.req.Notice))
	}
	closed := m.closeDetail()
	flushed := m.openPrompt(&pendingApproval{id: msg.id, req: msg.req, reply: msg.reply})
	m.notify(notifyApproval)
	return tea.Batch(closed, flushed)
}

func (m *model) approvalKey(k tea.KeyPressMsg) tea.Cmd {
	stroke := k.Keystroke()
	a := m.approval
	if stroke == "ctrl+c" {
		a.held = nil
		switch {
		case a.isLocal() && m.isStopping():
			return m.interrupt()
		case a.isLocal() && m.arrived.Sub(a.quiet) < keyGuard:
			a.quiet = later(a.quiet, m.arrived)
			return nil
		}
		switch a.kind {
		case promptRecovery:
			m.answer(permission.ChoiceDeny)
			m.stopOpening()
		case promptDefaults:
			m.answerDefaults(false)
		case promptLeftovers:
			return m.answerLeftovers(false)
		case promptLeave:
			m.answerLeave(false)
		default:
			m.stopRun()
			m.closeApproval()
		}
		return nil
	}
	if a.texting {
		return m.textKey(stroke, k)
	}
	if erasesBack(stroke) {
		a.stray = ""
	}
	if m.arrived.Sub(a.quiet) < keyGuard {
		a.quiet = later(a.quiet, m.arrived)
		switch {
		case printable(k) && m.input.Value() == "" && a.stray == "":
			a.stray = k.Text
			return nil
		case printable(k):
			return m.takeTyped(k.Text)
		}
		return nil
	}
	if stroke == "enter" && m.arrived.Sub(a.viewed) < keyGuard {
		a.viewed = later(a.viewed, m.arrived)
		return nil
	}
	if a.takesWords() {
		m.answerWords(stroke, k)
		return nil
	}
	if printable(k) {
		return m.promptLetter(stroke, k)
	}
	if a.held != nil && stroke == "enter" && !a.scrollsBy(a.held.Keystroke()) {
		return m.answerHeld()
	}
	a.held = nil
	return m.promptAction(stroke)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (m *model) promptAction(stroke string) tea.Cmd {
	if m.approval.kind == promptQuestion {
		m.questionKey(stroke)
		return nil
	}
	if m.scrollKey(stroke) {
		return nil
	}
	switch m.approval.kind {
	case promptRecovery:
		if choice, ok := recoveryKeys[stroke]; ok && m.mayApprove() && (choice != session.ChoiceTerminate || m.approval.call.Identity == execSame) {
			m.chooseRecovery(choice)
		}
		return nil
	case promptDefaults:
		switch stroke {
		case "y", "shift+y", "enter":
			if m.mayApprove() {
				m.answerDefaults(true)
			}
		case "n", "shift+n", "esc":
			m.answerDefaults(false)
		}
		return nil
	case promptLeftovers:
		switch stroke {
		case "y", "shift+y", "enter":
			if m.mayApprove() {
				return m.answerLeftovers(true)
			}
		case "n", "shift+n", "esc":
			return m.answerLeftovers(false)
		}
		return nil
	case promptLeave:
		switch stroke {
		case "y", "shift+y":
			if m.mayApprove() {
				return m.answerLeave(true)
			}
		case "n", "shift+n", "esc":
			m.answerLeave(false)
		}
		return nil
	}
	if m.approval.always != nil {
		return m.alwaysKey(stroke)
	}
	if m.approval.session {
		return m.sessionKey(stroke)
	}
	if m.approval.batch {
		return m.batchKey(stroke)
	}
	if m.approval.isEdit() {
		return m.editKey(stroke)
	}
	switch stroke {
	case "y", "shift+y", "enter":
		if m.mayApprove() {
			m.answer(permission.ChoiceAllowOnce)
		}
	case "a", "shift+a":
		if m.mayApprove() && m.offersAlways() && m.approval.isTool() {
			m.answer(permission.ChoiceAlwaysAllow)
			return nil
		}
		if m.mayApprove() && m.offersAlways() {
			m.approval.always = &alwaysChoice{choices: m.approval.req.Offer.Entries}
			return m.resetApprovalView()
		}
	case "s", "shift+s":
		if m.mayApprove() && m.offersSession() {
			m.approval.session = true
			return m.resetApprovalView()
		}
	case "b", "shift+b":
		return m.openBatch()
	case "n", "shift+n", "esc":
		m.answer(permission.ChoiceDeny)
	}
	return nil
}

func (m *model) editKey(stroke string) tea.Cmd {
	approvable := m.mayApprove() && m.approval.req.Action.Edit.Path != ""
	switch stroke {
	case "y", "shift+y", "enter":
		if approvable {
			m.answer(permission.ChoiceAllowOnce)
		}
	case "b", "shift+b":
		return m.openBatch()
	case "n", "shift+n", "esc":
		m.answer(permission.ChoiceDeny)
	}
	return nil
}

func (m *model) openBatch() tea.Cmd {
	if !m.offersBatch() {
		return nil
	}
	m.approval.batch = true
	return m.resetApprovalView()
}

func (m *model) batchKey(stroke string) tea.Cmd {
	switch stroke {
	case "y", "shift+y", "enter":
		if m.mayApprove() && m.batchPathsKnown() {
			m.answer(permission.ChoiceAllowBatch)
		}
	case "o", "shift+o":
		m.approval.batch = false
		return m.resetApprovalView()
	case "n", "shift+n", "esc":
		m.answer(permission.ChoiceDenyBatch)
	}
	return nil
}

func (m *model) alwaysKey(stroke string) tea.Cmd {
	a := m.approval
	switch stroke {
	case "y", "shift+y", "enter":
		if m.mayApprove() {
			m.answerAlways()
		}
	case "p", "shift+p":
		a.always.index = (a.always.index + 1) % len(a.always.choices)
		return m.resetApprovalView()
	case "n", "shift+n", "esc":
		a.always = nil
		return m.resetApprovalView()
	}
	return nil
}

func (m *model) sessionKey(stroke string) tea.Cmd {
	switch stroke {
	case "enter":
		if m.mayApprove() {
			m.answer(permission.ChoiceAllowSession)
		}
	case "n", "shift+n", "esc":
		m.approval.session = false
		return m.resetApprovalView()
	}
	return nil
}

var recoveryKeys = map[string]session.RecoveryChoice{
	"w":       session.ChoiceWait,
	"shift+w": session.ChoiceWait,
	"t":       session.ChoiceTerminate,
	"shift+t": session.ChoiceTerminate,
	"c":       session.ChoiceCarryOn,
	"shift+c": session.ChoiceCarryOn,
}

func (m *model) scrollKey(stroke string) bool {
	switch stroke {
	case "up", "k":
		m.scrollApproval(-1)
	case "down", "j":
		m.scrollApproval(1)
	case "pgup":
		m.pageApproval(-1)
	case "pgdown", "space":
		m.pageApproval(1)
	case "home":
		m.scrollApproval(-1 << 30)
	case "end":
		m.scrollApproval(1 << 30)
	default:
		return false
	}
	return true
}

func (m *model) answer(choice permission.Choice) {
	if m.approval == nil {
		return
	}
	switch m.approval.kind {
	case promptRecovery:
		select {
		case m.approval.choose <- session.ChoiceNone:
		default:
		}
		m.closeApproval()
		return
	case promptDefaults:
		m.answerDefaults(false)
		return
	case promptLeftovers, promptLeave:
		m.closeApproval()
		return
	case promptQuestion:
		m.replyQuestion(questionReply{cancelled: true})
		return
	}
	m.reply(permission.Answer{Choice: choice})
}

func (m *model) reply(answer permission.Answer) {
	select {
	case m.approval.reply <- answer:
	default:
	}
	asked := m.approval.req
	m.closeApproval()
	m.noteAnswered(asked, answer.Choice)
}

func (m *model) closeApproval() {
	if m.approval == nil {
		return
	}
	m.leftTyping = m.approval.texting
	m.approval = nil
	if m.quitting {
		return
	}
	m.input.Focus()
	if len(m.setAside) > 0 {
		waiting := m.setAside[0]
		m.setAside = m.setAside[1:]
		m.showPrompt(waiting)
	}
}

func (m *model) suspend() tea.Cmd {
	if m.approval != nil {
		m.approval.held = nil
	}
	if err := m.cfg.JobControl(); err != nil {
		m.commitWarning(cantSuspend + m.sanitize(err.Error()))
		return nil
	}
	release, restore := m.releaseTerminal, m.restoreTerminal
	return func() tea.Msg {
		if err := release(); err != nil {
			return resumedMsg{err: fmt.Errorf("giving the terminal back: %w", err)}
		}
		stopErr := stopUntilContinued()
		if err := restore(); err != nil {
			return resumedMsg{err: errors.Join(stopErr, fmt.Errorf("taking the terminal again: %w", err))}
		}
		return resumedMsg{err: stopErr}
	}
}

func stopUntilContinued() error {
	continued := make(chan os.Signal, 1)
	signal.Notify(continued, syscall.SIGCONT)
	defer signal.Stop(continued)
	if err := syscall.Kill(0, syscall.SIGSTOP); err != nil {
		return err
	}
	<-continued
	return nil
}
