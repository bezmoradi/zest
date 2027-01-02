package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type openPurpose int

const (
	openFirst openPurpose = iota
	openNew
	openResume
	openFork
	openReload
	openApply
)

type afterOpening int

const (
	thenNothing afterOpening = iota
	thenSend
	thenQueue
	thenLeave
)

type openingSession struct {
	purpose  openPurpose
	target   string
	cancel   context.CancelFunc
	open     func(context.Context) (Session, error)
	ctx      context.Context
	begun    bool
	done     chan struct{}
	result   *Session
	started  time.Time
	stopping bool
	waiting  string
	fork     *forkOpening
	then     afterOpening
	use      string
}

func (m *model) openSession(purpose openPurpose, target string, open func(context.Context) (Session, error)) tea.Cmd {
	ctx, cancel := context.WithCancel(m.parent)
	o := &openingSession{purpose: purpose, target: target, open: open, ctx: ctx, cancel: cancel, done: make(chan struct{}), started: time.Now(), use: m.takeUse()}
	m.opening = o
	m.frameGen++
	m.cursor.show()
	return tea.Batch(m.beginOpening(), m.nextFrame())
}

func (m *model) beginOpening() tea.Cmd {
	o := m.opening
	if o == nil || o.begun || len(m.saves) > 0 && !o.stopping {
		return nil
	}
	o.begun = true
	return func() tea.Msg {
		s, err := o.open(o.ctx)
		if err == nil {
			o.result = &s
		}
		close(o.done)
		return sessionMsg{open: o, session: s, err: err}
	}
}

func (m *model) stopOpening() {
	if m.opening == nil || m.opening.stopping {
		return
	}
	m.opening.stopping = true
	m.opening.cancel()
}

func (m *model) newSession() tea.Cmd {
	m.own = ownChanges{}
	return m.startNewSession(false)
}

func (m *model) startNewSession(own bool) tea.Cmd {
	want := NewSession{Model: m.session.Info.Model, Own: own, KeptChoices: m.keptChoices()}
	sessions := m.sessions
	return m.openSession(openNew, "", func(ctx context.Context) (Session, error) {
		return sessions.New(ctx, want)
	})
}

func (m *model) sessionPicked(id string) tea.Cmd {
	if id == m.session.Info.ID {
		m.panelDone()
		m.commitInfo([]cell{{"already in session ", asDetail}, {m.reveal(id), asActive}})
		return nil
	}
	m.panelDone()
	return m.resumePicked(id)
}

func (m *model) resumePicked(id string) tea.Cmd {
	sessions := m.sessions
	return m.openSession(openResume, id, func(ctx context.Context) (Session, error) {
		return sessions.Resume(ctx, id)
	})
}

func (m *model) onSession(msg sessionMsg) tea.Cmd {
	if msg.open != m.opening {
		if msg.err == nil {
			if err := closeSession(msg.session); err != nil {
				m.commitError("couldn't close the journal of a session opened after you moved on: " + m.errorText(err))
			}
		}
		return nil
	}
	o := m.opening
	m.opening = nil
	o.cancel()
	m.frameGen++
	if m.approval != nil && !m.approval.isLocal() {
		m.closeApproval()
	}
	if o.purpose == openApply {
		return m.onApplied(o, msg.session, msg.err)
	}
	if untested, ok := errors.AsType[*UntestedModelError](msg.err); ok && !o.stopping && m.panel == nil {
		return m.testedFirst(untested.Model, func() tea.Cmd { return m.resumePicked(o.target) })
	}
	if msg.err != nil {
		failed := m.openFailed(o, msg.err)
		if o.stopping {
			m.holdIfDue(agentdomain.WakeAfterOpening)
			return failed
		}
		return tea.Batch(failed, m.wakeIfDue())
	}
	if o.purpose == openReload {
		return tea.Batch(m.onReloaded(o, msg.session), m.keyAfterOpen(o.then))
	}
	m.countUse(o.use)
	m.resume = ""
	old := m.session
	m.session, m.forkedFrom = msg.session, ""
	m.takeOtherItems()
	m.usage, m.spent = msg.session.Usage, msg.session.Usage.Spent()
	if m.lastEnd != tabCleared {
		m.lastEnd = tabIdle
	}
	m.openCalls = newOpenCalls()
	m.forgetBuild()
	m.autopilotOn = msg.session.Autopilot != nil && msg.session.Autopilot.Autopilot()
	if msg.session.Reloaded.changes(builderKey) {
		m.builderChosen = false
	}
	m.carryBuilder()
	if (o.purpose == openNew || o.purpose == openFork) && !msg.session.Reloaded.changes(readOnlyKey) {
		m.carryReadOnly(m.readOnly)
	} else {
		m.readOnly = msg.session.ReadOnly != nil && msg.session.ReadOnly.ReadOnly()
	}
	if o.purpose != openFirst {
		m.leaveUnsent(old, o.purpose)
		m.forgetSentImages()
		if err := closeSession(old); err != nil {
			m.commitError("couldn't close the previous session's journal: " + m.errorText(err))
		}
	}
	var opened tea.Cmd
	switch {
	case o.purpose == openFork:
		m.forkedFrom = o.fork.from
		m.shareWithFork(o.fork.from, msg.session)
		m.keepResumedImages(msg.session)
		opened = m.forkOpened(msg.session, o.fork)
	case o.purpose == openNew:
		m.showReloaded(msg.session)
		m.switchProvider(msg.session.Provider)
		m.keepSessionOnly()
		m.commitDone([]cell{{"new session ", asDetail}, {m.reveal(msg.session.Info.ID), asActive}},
			m.startsOn(msg.session))
	case msg.session.Resumed:
		m.keepSessionOnly()
		m.commitResumed(msg.session)
		m.keepResumedImages(msg.session)
		m.tellPendingBuild(msg.session)
		if msg.session.Interrupted {
			m.resume = suggestContinue
		}
	}
	for _, n := range msg.session.Notices {
		m.commitNotice(n)
	}
	if off := m.hooksOffNote(); m.readOnly && off != "" && (o.purpose == openFirst || msg.session.Resumed) {
		m.commitWarning("read-only mode is on: " + off)
	}
	switch {
	case o.purpose != openFirst:
		m.sayWithoutUndo()
	case !m.readOnly:
		m.sayAutopilot()
	}
	m.wantsModels = m.unlistedModel() != ""
	if o.purpose == openNew || o.purpose == openFirst && !msg.session.Resumed {
		m.nameGuide()
	}
	listen := tea.Batch(opened, m.listenWatch())
	if o.purpose == openFirst {
		listen = tea.Batch(listen, m.scanLeftovers())
	}
	if o.purpose == openFirst && strings.TrimSpace(m.cfg.Prompt) != "" {
		listen = tea.Batch(listen, m.readPictures(agentdomain.PromptImagePaths(m.cfg.Prompt), m.giveFirstBack, m.startFirst))
	}
	listen = tea.Batch(listen, m.bringBackUnsent(o))
	if m.pictures != 0 {
		m.held = append(m.held, heldMsg{msg: afterOpenMsg{open: o}, at: m.arrived})
		return listen
	}
	return tea.Batch(listen, m.keyAfterOpen(o.then))
}

func (m *model) tellPendingBuild(s Session) {
	switch {
	case s.PendingBuild == nil:
	case s.PendingBuild.Text == "":
		m.commitWarning(agentdomain.StoppedMidBuild)
	default:
		m.commitWarning(agentdomain.ReportWaits)
	}
}

func (m *model) startsOn(s Session) []cell {
	model := []cell{{"model ", asDetail}, {m.friendlyModel(s.Info.Model), asValue}}
	if s.Provider == nil || s.Provider.SameService {
		return model
	}
	return append([]cell{{"provider ", asDetail}, {m.providerLabel(s.Provider.Name) + s.Provider.Plan.With(), asValue}, {separator, asDetail}}, model...)
}

func (m *model) startFirst(named pictures) tea.Cmd {
	att, ok := m.collect(m.cfg.Prompt, named)
	if !ok {
		return m.giveFirstBack()
	}
	prompt := m.cfg.HideKeys(m.cfg.Prompt)
	m.noteHiddenKey(m.cfg.Prompt, prompt)
	return m.startRun(prompt, prompt, att)
}

func (m *model) giveFirstBack() tea.Cmd {
	m.leavePastPrompt()
	text := m.cfg.Prompt
	if m.typesOwnCommand() {
		m.putDraftAway()
		m.emptyInput()
	} else if typed := m.typedText(); typed != "" {
		text += betweenTexts + typed
	}
	m.setInput(m.asMessage(text))
	return nil
}

func (m *model) keyAfterOpen(then afterOpening) tea.Cmd {
	if then == thenNothing {
		return nil
	}
	m.clearHint()
	switch then {
	case thenSend:
		return m.submit(false)
	case thenQueue:
		return m.submit(true)
	case thenLeave:
		if m.run == nil && m.input.Value() == "" {
			return m.quit(agentdomain.ExitSuccess)
		}
	}
	return nil
}

func (m *model) openFailed(o *openingSession, err error) tea.Cmd {
	stopped := o.stopping || errors.Is(err, context.Canceled)
	text := m.errorText(err)
	switch o.purpose {
	case openFirst:
		if stopped {
			m.commitWarning("stopped before the session opened; nothing was sent")
			return m.quit(agentdomain.ExitInterrupted)
		}
		m.commitError("couldn't open the session: " + text)
		return m.quit(agentdomain.ExitError)
	case openNew:
		if stopped {
			m.commitWarning("stopped starting a new session; still in session " + m.reveal(m.session.Info.ID))
			return nil
		}
		m.commitError("couldn't start a new session: " + text)
	case openReload:
		if stopped {
			m.commitWarning("stopped reloading; nothing changed")
			return nil
		}
		m.commitFailure(err, "nothing changed")
	case openFork:
		if stopped {
			m.commitWarning("stopped forking; still in session " + m.reveal(m.session.Info.ID))
			return nil
		}
		m.commitError("couldn't fork the session: " + text)
	default:
		if stopped {
			m.commitWarning("stopped resuming " + m.reveal(o.target) + "; still in session " + m.reveal(m.session.Info.ID))
			return nil
		}
		m.commitError(resumeFailure(m.reveal(o.target), err, text))
	}
	return nil
}

func resumeFailure(target string, err error, text string) string {
	switch {
	case errors.Is(err, session.ErrNotFound):
		return text + separator + "`/sessions` lists them"
	case namesSession(text, target):
		return text
	}
	return "couldn't resume " + target + ": " + text
}

func namesSession(text, id string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], id)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(id)
		if (start == 0 || !sessionIDByte(text[start-1])) && (end == len(text) || !sessionIDByte(text[end])) {
			return true
		}
		from = start + 1
	}
}

func sessionIDByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.'
}

func closeSession(s Session) error {
	if s.Close == nil {
		return nil
	}
	return s.Close()
}

func (m *model) onChoice(msg choiceMsg) tea.Cmd {
	if m.approval != nil && !m.approval.isLocal() {
		m.answer(permission.ChoiceDeny)
	}
	if m.opening == nil || m.opening.stopping || m.quitting {
		msg.reply <- session.ChoiceNone
		return nil
	}
	return m.openPrompt(&pendingApproval{kind: promptRecovery, id: msg.id, call: msg.call, choose: msg.reply})
}

var choiceText = map[session.RecoveryChoice]string{
	session.ChoiceWait:      "you chose to wait for it",
	session.ChoiceTerminate: "you chose to terminate it",
	session.ChoiceCarryOn:   "you chose to carry on; its outcome is unknown",
}

func recoveredWhose(call session.RunningCall) string {
	switch {
	case call.Agent == session.AgentBuilder:
		return "a builder's command"
	case call.Agent == session.AgentOfUser:
		return "an agent's command"
	case call.ParentCallID != "":
		return "a `/review` reviewer's command"
	}
	return "a command"
}

func (m *model) chooseRecovery(choice session.RecoveryChoice) {
	a := m.approval
	select {
	case a.choose <- choice:
	default:
	}
	pgid := a.call.Launch.PGID
	m.commitWarning(fmt.Sprintf("%s from before the crash was still running in process group %d", recoveredWhose(a.call), pgid))
	m.commitCommand(a.call.Action.Command)
	text := choiceText[choice]
	m.commitOutcome(text, asWarning)
	if choice == session.ChoiceWait && m.opening != nil {
		m.opening.waiting = fmt.Sprintf("waiting for process group %d to end", pgid)
	}
	m.closeApproval()
}

func (m *model) sessionsCommand(args []string) {
	if len(args) != 0 {
		m.commitError("usage: `/sessions`, with no arguments")
		return
	}
	m.openPicker(settingSession)
}

func (m *model) folderSessions() (mine []session.Summary, folder string) {
	all, err := m.sessions.List()
	if err != nil {
		m.commitError("couldn't list the sessions: " + m.errorText(err))
		return nil, ""
	}
	folder = shortPath(m.reveal(m.session.Info.Root), m.home)
	for _, s := range all {
		if s.Root == m.session.Info.Root || (s.Root == "" && s.Unreadable != nil) {
			mine = append(mine, s)
		}
	}
	if len(mine) == 0 {
		m.commitInfo([]cell{{"no saved sessions in ", asDetail}, {folder, asValue}, {" yet; a session is saved once you send your first prompt", asDetail}})
	}
	return mine, folder
}

func (m *model) sessionChoices(mine []session.Summary) []settingChoice {
	now := time.Now()
	choices := make([]settingChoice, 0, len(mine))
	for _, s := range mine {
		id, words, note := m.reveal(s.ID), s.OpeningWords(m.prose), m.outside().holding(conversation.OwnWords(s.Unreadable), s.Note())
		row := screen.Record{Name: id, Values: details(timeShown(s.LastActivity, now)), Text: details(m.friendlyModel(s.Model)), After: words}
		if s.ID == m.session.Info.ID {
			row.Text = withMark(row.Text, "current")
		}
		if note != "" {
			row.Below = details("(" + note + ")")
		}
		c := settingChoice{value: s.ID, row: row, search: strings.ToLower(id + "\n" + words)}
		if s.Unreadable != nil || s.Older {
			c.refusal = id + ": " + note
		}
		choices = append(choices, c)
	}
	return choices
}

type pastKind int

const (
	pastUser pastKind = iota
	pastAssistant
	pastNotice
	pastHook
	pastWeb
	pastBuild
	pastOwn
)

type pastText struct {
	kind  pastKind
	text  string
	hook  agentdomain.HookRun
	web   conversation.WebCall
	facts []string
	own   session.OwnCommand
	waits bool
}

func recordedChanges(b session.BuildReport) agentdomain.BuildChanges {
	c := agentdomain.BuildChanges{Unchanged: b.Unchanged, ChangedCount: b.ChangedCount, EditedOutside: b.EditedOutside, CallsAfterReport: b.CallsAfterReport}
	for _, f := range b.ChangedFiles {
		c.ChangedFiles = append(c.ChangedFiles, agentdomain.ChangedFile{Path: f.Path, How: string(f.Change)})
	}
	return c
}

func resumedTexts(s Session, shown int) ([]pastText, int) {
	var all []pastText
	ownLeft := 0
	for _, runs := range s.OwnRuns {
		ownLeft += len(runs)
	}
	addOwn := func(at int) {
		for _, ran := range s.OwnRuns[at] {
			all = append(all, pastText{kind: pastOwn, own: ran, waits: ownLeft <= s.OwnRunsWaiting})
			ownLeft--
		}
	}
	addBuilds := func(at int) {
		for _, b := range s.Builds[at] {
			if facts := recordedChanges(b).Facts(); len(facts) > 0 {
				all = append(all, pastText{kind: pastBuild, facts: facts})
			}
		}
	}
	for i, msg := range s.History {
		addOwn(i)
		addBuilds(i)
		if z, ok := s.FromZest[i]; ok {
			if past, shown := zestText(z); shown {
				all = append(all, past)
			}
			continue
		}
		for _, call := range s.WebCalls[i] {
			all = append(all, pastText{kind: pastWeb, web: call})
		}
		user := msg.Role == conversation.RoleUser
		text := msg.Text()
		if line, ok := s.Typed[i]; ok {
			text = line
		} else if user {
			text = typedText(text)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		kind := pastAssistant
		if user {
			kind = pastUser
		}
		all = append(all, pastText{kind: kind, text: text})
	}
	addOwn(len(s.History))
	addBuilds(len(s.History))
	if len(all) <= shown {
		return all, 0
	}
	return all[len(all)-shown:], len(all) - shown
}

func typedText(sent string) string {
	return session.StripBlocks(sent, instructions.StripBlocks)
}

func zestText(z session.ZestMessage) (pastText, bool) {
	switch {
	case z.Type == session.RecordOutputLimitContinue:
		return pastText{kind: pastNotice, text: agentdomain.OutputLimitContinue{Try: z.Try}.Notice()}, true
	case z.Type == session.RecordLimitSummary && z.Limit != "":
		return pastText{kind: pastNotice, text: agentdomain.LimitSummaryNotice(agentdomain.LimitKind(z.Limit))}, true
	case z.Type == session.RecordHookRun && z.Hook.Status == session.HookStatusFailed:
		hook := agentdomain.Hook{Event: agentdomain.HookEvent(z.Hook.Event), Command: z.Hook.Command}
		return pastText{kind: pastHook, hook: agentdomain.HookRun{Hook: hook, Status: agentdomain.HookFailed, ExitCode: z.Hook.ExitCode, HasExitCode: z.Hook.HasExitCode}}, true
	}
	return pastText{}, false
}

func tokensInContext(n int64) string {
	if n == 0 {
		return ""
	}
	return conversation.GroupDigits(n) + " tokens in context"
}

func (m *model) commitResumed(s Session) {
	id := m.reveal(s.Info.ID)
	model := m.friendlyModel(s.Info.Model)
	texts, earlier := resumedTexts(s, m.cfg.Display.ResumedMessages)
	draws := make([]func() []string, 0, len(texts))
	for _, t := range texts {
		draws = append(draws, m.pastLines(t))
	}
	line := []cell{{"resumed session ", asDetail}, {id, asActive}, {separator, asDetail}, {"model ", asDetail}, {model, asValue}}
	if size := tokensInContext(s.ContextTokens); size != "" {
		line = append(line, cell{separator, asDetail}, cell{size, asDetail})
	}
	m.commit(func() string {
		out := m.look.messageLines(screen.Done, m.width, line)
		out[0] = "\n" + out[0]
		if earlier > 0 {
			out = append(out, m.look.noteLines(m.width, agentdomain.CountOf(earlier, "earlier message", "earlier messages"))...)
		}
		for _, draw := range draws {
			out = append(out, draw()...)
		}
		return strings.Join(out, "\n")
	})
}

func (m *model) resumedLines(lines []string, more string) []string {
	most := m.cfg.Display.ResumedLines
	if most == 0 || len(lines) <= most {
		return lines
	}
	return append(lines[:most], more)
}

func (m *model) pastLines(t pastText) func() []string {
	if t.kind == pastHook {
		return m.hookLines(t.hook)
	}
	if t.kind == pastWeb {
		glyph, text, how := m.webCall(t.web)
		return func() []string { return callLines(m.th, m.width, glyph, text, how) }
	}
	if t.kind == pastBuild {
		return m.buildFactLines(t.facts)
	}
	if t.kind == pastOwn {
		return m.pastOwnLines(t.own, t.waits)
	}
	if t.kind == pastNotice {
		text := m.sanitize(t.text)
		return func() []string { return warningLines(m.th, m.width, text) }
	}
	text := m.prose(t.text)
	if t.kind == pastAssistant {
		blocks := parseBlocks(strings.Split(expandTabs(strings.Trim(text, "\n")), "\n"))
		return func() []string { return m.pastAnswerLines(blocks) }
	}
	return func() []string { return m.pastPromptLines(text) }
}
