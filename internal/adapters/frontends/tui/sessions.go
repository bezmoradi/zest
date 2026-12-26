package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const resumedLines = 3

type openPurpose int

const (
	openFirst openPurpose = iota
	openNew
	openResume
	openFork
)

type openingSession struct {
	purpose  openPurpose
	target   string
	cancel   context.CancelFunc
	done     chan struct{}
	result   *Session
	started  time.Time
	stopping bool
	waiting  string
	fork     *forkOpening
	then     string
	use      string
}

func (m *model) openSession(purpose openPurpose, target string, open func(context.Context) (Session, error)) tea.Cmd {
	ctx, cancel := context.WithCancel(m.parent)
	o := &openingSession{purpose: purpose, target: target, cancel: cancel, done: make(chan struct{}), started: time.Now(), use: m.takeUse()}
	m.opening = o
	m.frameGen++
	m.cursor.show()
	work := func() tea.Msg {
		s, err := open(ctx)
		if err == nil {
			o.result = &s
		}
		close(o.done)
		return sessionMsg{open: o, session: s, err: err}
	}
	return tea.Batch(work, m.nextFrame())
}

func (m *model) stopOpening() {
	if m.opening == nil || m.opening.stopping {
		return
	}
	m.opening.stopping = true
	m.opening.cancel()
}

func (m *model) newSession() tea.Cmd {
	model := m.session.Info.Model
	if m.next != "" {
		model = m.next
	}
	sessions := m.sessions
	return m.openSession(openNew, "", func(ctx context.Context) (Session, error) {
		return sessions.New(ctx, model)
	})
}

func (m *model) resumeCommand(args []string) tea.Cmd {
	switch {
	case len(args) == 0:
		m.openPicker(settingSession)
		return nil
	case len(args) > 1:
		m.commitUsage("usage: /resume [<id>], with at most one session ID; /sessions lists them")
		return nil
	}
	id := args[0]
	if id == m.session.Info.ID {
		m.commitInfo([]span{{"already in session ", m.th.muted}, {m.reveal(id), m.th.accent}})
		return nil
	}
	sessions := m.sessions
	return m.openSession(openResume, id, func(ctx context.Context) (Session, error) {
		return sessions.Resume(ctx, id)
	})
}

func (m *model) onSession(msg sessionMsg) tea.Cmd {
	if msg.open != m.opening {
		if msg.err == nil {
			if err := closeSession(msg.session); err != nil {
				m.commitError("couldn't close the journal of a session opened after you moved on: " + m.sanitize(err.Error()))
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
	if msg.err != nil {
		failed := m.openFailed(o, msg.err)
		if o.stopping {
			m.holdIfDue(agentdomain.WakeAfterOpening)
			return failed
		}
		return tea.Batch(failed, m.wakeIfDue())
	}
	m.countUse(o.use)
	m.resume = ""
	old := m.session
	m.session, m.forkedFrom = msg.session, ""
	m.usage = msg.session.Usage
	m.edits = map[string]permission.EditChange{}
	m.skillReads = map[string]permission.SkillRead{}
	m.notesCalls = map[string]int{}
	m.toolboxCalls = map[string]permission.ToolboxLookup{}
	m.callLines = map[string]permission.Action{}
	m.mcpCalls = nil
	m.fileReads = map[string]permission.FileRead{}
	m.searches = map[string]permission.Action{}
	m.explores = map[string]exploreStart{}
	m.shellCalls = map[string]permission.Action{}
	m.afterHooks = map[string][]func(){}
	m.autopilotOn = msg.session.Autopilot != nil && msg.session.Autopilot.Autopilot()
	m.carryBuilder()
	if o.purpose == openNew || o.purpose == openFork {
		m.carryReadOnly(m.readOnly)
	} else {
		m.readOnly = msg.session.ReadOnly != nil && msg.session.ReadOnly.ReadOnly()
	}
	if o.purpose != openFirst {
		m.leaveUnsent(old, o.purpose)
		m.forgetSentImages()
		if err := closeSession(old); err != nil {
			m.commitError("couldn't close the previous session's journal: " + m.sanitize(err.Error()))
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
		m.next = ""
		m.switchProvider(msg.session.Provider)
		m.keepSessionOnly()
		m.commitDone([]span{{"new session ", m.th.muted}, {m.reveal(msg.session.Info.ID), m.th.accent}, {", saved with its first prompt", m.th.muted}},
			[]span{{"model ", m.th.muted}, {m.friendlyModel(msg.session.Info.Model), m.th.plain}})
	case msg.session.Resumed:
		m.keepSessionOnly()
		m.commitResumed(msg.session)
		m.keepResumedImages(msg.session)
		if msg.session.Interrupted {
			m.resume = suggestContinue
		}
	}
	for _, n := range msg.session.Notices {
		m.commitNotice(m.sanitize(n))
	}
	if off := m.hooksOffNote(); m.readOnly && off != "" && (o.purpose == openFirst || msg.session.Resumed) {
		m.commitNotice("read-only mode is on: " + off)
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
	if typed := m.typedText(); typed != "" {
		text += betweenTexts + typed
	}
	m.setInput(text)
	return nil
}

func (m *model) keyAfterOpen(stroke string) tea.Cmd {
	if stroke == "" {
		return nil
	}
	m.clearHint()
	switch stroke {
	case "enter":
		return m.submit(false)
	case "alt+enter":
		return m.submit(true)
	case "ctrl+d":
		if m.run == nil && m.input.Value() == "" {
			return m.quit(agentdomain.ExitSuccess)
		}
	}
	return nil
}

func (m *model) openFailed(o *openingSession, err error) tea.Cmd {
	stopped := o.stopping || errors.Is(err, context.Canceled)
	text := m.sanitize(err.Error())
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
	case errors.Is(err, session.ErrNotFound), errors.Is(err, session.ErrInvalidID):
		return text + separator + "/sessions lists them"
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

func (m *model) commitError(text string) {
	m.using = ""
	m.commit(func() string {
		return strings.Join(problemRows(m.th, text, m.width), "\n")
	})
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
	case call.ParentCallID != "":
		return "a /review reviewer's command"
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
	m.commitNotice(fmt.Sprintf("%s from before the crash was still running in process group %d", recoveredWhose(a.call), pgid))
	m.commitCommand(a.call.Action.Command)
	text := choiceText[choice]
	m.commit(func() string {
		return strings.Join(gutter(span{"  " + glyphResult + " ", m.th.muted}, "    ", wrapLines(text, m.width-4), m.th.warning), "\n")
	})
	if choice == session.ChoiceWait && m.opening != nil {
		m.opening.waiting = fmt.Sprintf("waiting for process group %d to end", pgid)
	}
	m.closeApproval()
}

func (m *model) sessionsCommand(args []string) {
	if len(args) != 0 {
		m.commitUsage("usage: /sessions, with no arguments")
		return
	}
	mine, shown := m.folderSessions()
	if len(mine) == 0 {
		return
	}
	rows := make([]reportRow, 0, len(mine))
	for _, s := range mine {
		cols := m.sessionCols(s)
		row := reportRow{
			cols:  []span{{cols[0], m.th.accentRegular}, {cols[1], m.th.muted}},
			value: []span{{strings.Join(slices.DeleteFunc(cols[2:], func(c string) bool { return c == "" }), "  "), m.th.muted}},
		}
		if s.ID == m.session.Info.ID {
			row.mark = span{"→ ", m.th.accent}
		}
		rows = append(rows, row)
	}
	m.commitReport(report{heading: "Sessions in " + shown, groups: [][]reportRow{rows}, closing: "/resume <id> switches to one"})
}

func (m *model) folderSessions() (mine []session.Summary, folder string) {
	all, err := m.sessions.List()
	if err != nil {
		m.commitError("couldn't list the sessions: " + m.sanitize(err.Error()))
		return nil, ""
	}
	folder = shortPath(m.reveal(m.session.Info.Root), m.home)
	for _, s := range all {
		if s.Root == m.session.Info.Root || (s.Root == "" && s.Unreadable != "") {
			mine = append(mine, s)
		}
	}
	if len(mine) == 0 {
		m.commitInfo([]span{{"no saved sessions in ", m.th.muted}, {folder, m.th.plain}, {" yet; a session is saved with its first prompt", m.th.muted}})
	}
	return mine, folder
}

func (m *model) sessionCols(s session.Summary) []string {
	when := "-"
	if !s.LastActivity.IsZero() {
		when = s.LastActivity.UTC().Format(session.ListTime)
	}
	cols := []string{m.reveal(s.ID), when, m.friendlyModel(s.Model)}
	if note := s.Note(); note != "" {
		cols = append(cols, "("+m.sanitize(note)+")")
	}
	return cols
}

const sessionListCols = 3

func (m *model) openingWords(s session.Summary) string {
	return strings.Join(strings.Fields(m.sanitize(session.FirstLine(s.FirstPrompt, 0))), " ")
}

func (m *model) sessionChoices(mine []session.Summary) []settingChoice {
	choices := make([]settingChoice, 0, len(mine))
	for _, s := range mine {
		cols := m.sessionCols(s)
		c := settingChoice{value: s.ID, cols: cols[:min(len(cols), sessionListCols)], opening: m.openingWords(s)}
		if len(cols) > sessionListCols {
			c.note = cols[sessionListCols]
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
)

type pastText struct {
	kind  pastKind
	text  string
	hook  agentdomain.HookRun
	web   conversation.WebCall
	facts []string
}

func recordedChanges(b session.BuildReport) agentdomain.BuildChanges {
	c := agentdomain.BuildChanges{Unchanged: b.Unchanged, ChangedCount: b.ChangedCount, EditedOutside: b.EditedOutside}
	for _, f := range b.ChangedFiles {
		c.ChangedFiles = append(c.ChangedFiles, agentdomain.ChangedFile{Path: f.Path, How: string(f.Change)})
	}
	return c
}

func resumedTexts(s Session, shown int) ([]pastText, int) {
	var all []pastText
	for i, msg := range s.History {
		if z, ok := s.FromZest[i]; ok {
			if past, shown := zestText(z); shown {
				all = append(all, past)
			}
			continue
		}
		for _, call := range s.WebCalls[i] {
			all = append(all, pastText{kind: pastWeb, web: call})
		}
		for _, b := range s.Builds[i] {
			if facts := recordedChanges(b).Facts(); len(facts) > 0 {
				all = append(all, pastText{kind: pastBuild, facts: facts})
			}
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
	size := tokensInContext(s.ContextTokens)
	m.commit(func() string {
		th := m.th
		parts := []span{{"resumed session ", th.muted}, {id, th.accent}, {separator, th.muted}, {"model ", th.muted}, {model, th.plain}}
		if size != "" {
			parts = append(parts, span{separator, th.muted}, span{size, th.muted})
		}
		out := barred("  ", keyRows(parts, th.muted, m.width-2))
		out[0] = "\n" + spans(span{glyphDone + " ", th.success.Bold(true)}) + strings.TrimPrefix(out[0], "  ")
		if earlier > 0 {
			out = append(out, spans(span{"  " + agentdomain.CountOf(earlier, "earlier message", "earlier messages"), th.muted}))
		}
		for _, draw := range draws {
			out = append(out, draw()...)
		}
		return strings.Join(out, "\n")
	})
}

func (m *model) pastLines(t pastText) func() []string {
	if t.kind == pastHook {
		return m.hookLines(t.hook)
	}
	if t.kind == pastWeb {
		return m.webLines(t.web)
	}
	if t.kind == pastBuild {
		return m.buildFactLines(t.facts)
	}
	if t.kind == pastNotice {
		text := m.sanitize(t.text)
		return func() []string { return m.noticeLines(text) }
	}
	text := m.prose(t.text)
	if t.kind == pastAssistant {
		blocks := parseBlocks(strings.Split(expandTabs(strings.Trim(text, "\n")), "\n"))
		return func() []string {
			lines := renderBlocks(blocks, m.th, max(m.width-2, 1), true)
			if len(lines) > resumedLines {
				lines = append(lines[:resumedLines], spans(span{ellipsis, m.th.muted}))
			}
			return m.answerGutter(true, lines)
		}
	}
	return func() []string {
		lines := wrapLines(text, m.width-2)
		if len(lines) > resumedLines {
			lines = append(lines[:resumedLines], ellipsis)
		}
		return gutter(span{glyphUser + " ", m.th.user}, "  ", lines, m.th.muted)
	}
}
