package tui

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (m *model) prose(text string) string {
	return m.cfg.Sanitizer.Prose(text)
}

func (m *model) revealCut(text string) string {
	line := strings.TrimRight(text, `"`)
	shown, cut := strings.CutSuffix(line, ellipsis)
	if !cut {
		return m.reveal(text)
	}
	return m.reveal(shown) + ellipsis + text[len(line):]
}

func (m *model) askedWords(text string) string {
	return m.escapeSymbols(m.sanitize(text))
}

func (m *model) revealExact(text string) string {
	return m.escapeMarks(m.reveal(text))
}

func (m *model) escapeMarks(text string) string {
	if m.colorless {
		return permission.EscapeMarks(text)
	}
	return text
}

func (m *model) onEvent(ev agentdomain.Event) tea.Cmd {
	if ev.ParentCallID != "" {
		if b := m.buildOf(ev.ParentCallID); b != nil {
			return m.onBuilderEvent(b, ev)
		}
	}
	m.noteNews(ev.Kind)
	switch ev.Kind {
	case agentdomain.EventUserMessage:
		if ev.Steer {
			m.onSteered(ev.Text)
			return nil
		}
		m.promptSaved(ev.Seq)
		if ev.Skill != "" {
			m.commitSkillStarted(ev.Skill)
			m.countUse("/" + ev.Skill)
		}
	case agentdomain.EventTextDelta:
		m.onDelta(ev)
	case agentdomain.EventAssistantText:
		if m.liveSplit {
			m.liveSplit = false
			m.commitLiveRest("")
			break
		}
		skip := m.liveDoneBlocks()
		m.dropLive()
		text, hidden := m.cfg.Sanitizer.ProseCounted(ev.Text)
		m.commitAssistant(text, "", skip)
		m.commitHidden(hidden)
	case agentdomain.EventActionRequested:
		m.onRequested(ev.CallID, ev.Action)
	case agentdomain.EventActionRefused:
		m.refused.held[ev.CallID] = ev.Action
	case agentdomain.EventDecision:
		if !ev.Decision.Allowed && ev.Decision.Source != permission.SourceCancelled {
			m.showCall(ev.CallID)
			m.commitDenied(ev.Decision, m.blockedCalls[ev.CallID])
		}
		delete(m.blockedCalls, ev.CallID)
		m.hintPermissions()
	case agentdomain.EventActionResult:
		m.others.due = true
		if m.run != nil {
			m.run.helpers = 0
		}
		defer m.commitAfterHooks(ev.CallID)
		if m.hidesRefusal(ev.CallID, ev.Outcome) {
			return nil
		}
		asked := m.callLines[ev.CallID].Kind == permission.ActionQuestion
		if asked || ev.Outcome.Status == agentdomain.StatusNotRun || ev.Outcome.Status == agentdomain.StatusCancelled {
			m.showCall(ev.CallID)
		}
		delete(m.callLines, ev.CallID)
		m.noteOutput(m.outputTitle(ev.CallID), ev.Outcome.Content)
		if change, ok := m.edits[ev.CallID]; ok {
			delete(m.edits, ev.CallID)
			m.commitEditResult(ev.Outcome, change)
			return nil
		}
		if read, ok := m.skillReads[ev.CallID]; ok {
			delete(m.skillReads, ev.CallID)
			m.commitSkillRead(ev.Outcome, read)
			return nil
		}
		if read, ok := m.fileReads[ev.CallID]; ok {
			delete(m.fileReads, ev.CallID)
			m.commitFileRead(ev.Outcome, read)
			return nil
		}
		if search, ok := m.searches[ev.CallID]; ok {
			delete(m.searches, ev.CallID)
			m.commitSearch(ev.Outcome, search)
			return nil
		}
		if call, ok := m.shellCalls[ev.CallID]; ok {
			delete(m.shellCalls, ev.CallID)
			m.commitShellResult(ev.Outcome, call)
			return nil
		}
		if lookup, ok := m.toolboxCalls[ev.CallID]; ok {
			delete(m.toolboxCalls, ev.CallID)
			m.commitToolboxResult(ev.Outcome, lookup)
			return nil
		}
		if chars, ok := m.notesCalls[ev.CallID]; ok {
			delete(m.notesCalls, ev.CallID)
			m.commitNotesResult(ev.Outcome, chars)
			return nil
		}
		if m.takeExploreResult(ev.CallID, ev.Outcome) {
			if ev.Outcome.Started {
				m.buildOf(ev.CallID)
			}
			return nil
		}
		if m.takeMCPResult(ev.CallID, ev.Outcome) {
			return nil
		}
		if asked && ev.Outcome.Status == agentdomain.StatusCompleted {
			m.commitOutcome(m.sanitize(ev.Outcome.Summary), asDone|fixedColors)
			return nil
		}
		m.commitResult(ev.Outcome)
	case agentdomain.EventUsage:
		m.usage, m.spent = m.usage.Add(ev.Usage), m.spent.Add(ev.Usage.Spent())
	case agentdomain.EventFirstSnapshotAwaited, agentdomain.EventFirstSnapshotTaken:
		if m.run != nil {
			m.run.awaitsSnapshot = ev.Kind == agentdomain.EventFirstSnapshotAwaited
		}
	case agentdomain.EventHookStarted:
		if m.run != nil {
			m.run.hooks = append(m.run.hooks, ev.Hook.Hook)
		}
	case agentdomain.EventHookRun:
		m.hookEnded(ev.Hook.Hook)
		if m.hidesHook(ev.Hook) {
			return nil
		}
		if ev.Hook.Hook.Event == agentdomain.HookAfterTool && ev.Hook.CallID != "" {
			run := ev.Hook
			m.afterHooks[ev.Hook.CallID] = append(m.afterHooks[ev.Hook.CallID], func() { m.commitHook(run) })
			return nil
		}
		m.showCall(ev.Hook.CallID)
		m.commitHook(ev.Hook)
	case agentdomain.EventWeb:
		if m.live != nil {
			m.commitLiveRest("")
			m.liveSplit = true
		}
		m.commitWeb(ev)
	case agentdomain.EventExtensionRun:
		m.commitExtensionRun(ev.Extension)
	case agentdomain.EventDoorLine:
		m.showCall(ev.CallID)
		m.commitDoorUse(ev.Door)
	case agentdomain.EventNotice:
		notice := agentdomain.Notice{Text: m.shortFolders(ev.Text), Own: ev.Own}
		if _, held := m.afterHooks[ev.CallID]; held && ev.CallID != "" {
			m.afterHooks[ev.CallID] = append(m.afterHooks[ev.CallID], func() { m.commitNotice(notice) })
			break
		}
		m.commitNotice(notice)
	case agentdomain.EventWaiting:
		if m.run != nil {
			if wait := agentdomain.NewRetryWait(ev.Wait); wait.Until.After(m.run.waiting.Until) {
				m.run.waiting = wait
			}
		}
	case agentdomain.EventReading:
		if m.run != nil {
			m.run.reading = ev.Reading
		}
	case agentdomain.EventHelpersWaiting:
		if m.run != nil {
			m.run.helpers = ev.HelpersLeft
		}
	case agentdomain.EventOutputLimitContinue:
		m.commitWarning(ev.Continue.Notice())
	case agentdomain.EventBuildEnded:
		return m.onBuildEnded(ev)
	case agentdomain.EventPanel:
		m.onReviewProgress(ev.Panel)
	case agentdomain.EventRunEnd:
		for _, id := range slices.Sorted(maps.Keys(m.afterHooks)) {
			m.commitAfterHooks(id)
		}
		m.commitInterrupted()
		m.commitEnd(ev.End)
	}
	return nil
}

func (m *model) onDelta(ev agentdomain.Event) {
	if ev.Discard {
		mark := answerDiscarded
		if ev.Broken {
			mark = answerInterrupted
		}
		switch {
		case m.run != nil && m.run.stopping:
			m.commitInterrupted()
		case m.live == nil && m.liveSplit:
			m.commitAssistant("", mark, 1)
		case ev.Broken || m.liveDoneBlocks() > 0 || m.liveSplit:
			m.commitLiveRest(mark)
		default:
			m.dropLive()
		}
		m.liveSplit = false
		return
	}
	if ev.Text == "" {
		return
	}
	if m.live == nil {
		m.live = &liveText{stream: m.cfg.Sanitizer.NewProseStream()}
	}
	m.live.text.WriteString(m.live.stream.Write([]byte(ev.Text)))
	m.onlyWords = true
	if strings.Contains(ev.Text, "\n") {
		m.settleLive()
	}
}

func (m *model) liveDoneBlocks() int {
	if m.live == nil {
		return 0
	}
	return m.live.doneBlocks
}

func (m *model) settleLive() {
	live := m.live
	tail := live.text.String()[live.done:]
	raw := strings.Split(tail, "\n")
	blocks, starts := parseBlocksAt(strings.Split(expandTabs(tail), "\n"))
	settled := 0
	for settled+1 < len(blocks) && starts[settled+1] < len(raw)-1 {
		settled++
	}
	if settled == 0 {
		return
	}
	bottom, _ := m.bottomLines()
	room := m.frameRows() - len(bottom) - len(m.pollLine()) - 1
	if len(renderBlocks(blocks, m.look, m.answerWidth(), true)) <= room {
		return
	}
	for _, b := range blocks[:settled] {
		m.commitBlocks([]mdBlock{b}, live.doneBlocks == 0, "")
		live.doneBlocks++
	}
	for _, line := range raw[:starts[settled]] {
		live.done += len(line) + 1
	}
	live.shown = liveRender{}
}

func (m *model) dropLive() {
	if m.live != nil {
		m.live.stream.Flush()
	}
	m.live = nil
}

const (
	answerInterrupted = "(interrupted)"
	answerDiscarded   = "(discarded)"
)

func (m *model) commitInterrupted() {
	m.commitLiveRest(answerInterrupted)
}

func (m *model) commitLiveRest(mark string) {
	if m.live == nil {
		return
	}
	text := m.live.text.String() + m.live.stream.Flush()
	skip, hidden := m.live.doneBlocks, m.live.stream.Hidden()
	m.live = nil
	if strings.TrimSpace(text) == "" {
		return
	}
	m.commitAssistant(text, mark, skip)
	m.commitHidden(hidden)
}

func (m *model) commitHeader() {
	version := m.reveal(m.session.Info.ZestVersion)
	notices := slices.Clone(m.cfg.Notices)
	m.commitVersion(version)
	for _, notice := range notices {
		m.commitNotice(notice)
	}
	m.sayUnplaced()
}

func (m *model) commitUser(text string) {
	text = strings.TrimRightFunc(text, unicode.IsSpace)
	clean := m.prose(text)
	m.commitPrompt(clean)
}

func (m *model) commitAssistant(text, mark string, skip int) {
	text = strings.Trim(text, "\n")
	if strings.TrimSpace(text) == "" && mark == "" {
		return
	}
	blocks := parseBlocks(strings.Split(expandTabs(text), "\n"))
	rest := blocks[min(skip, len(blocks)):]
	if len(rest) == 0 && mark == "" {
		return
	}
	m.commitBlocks(rest, skip == 0, mark)
}

func (m *model) commitAfterHooks(callID string) {
	for _, printIt := range m.afterHooks[callID] {
		printIt()
	}
	delete(m.afterHooks, callID)
}

func (m *model) commitResult(o agentdomain.Outcome) {
	if o.Status == agentdomain.StatusNotRun && o.NotRun == agentdomain.NotRunDenied {
		return
	}
	firstLine := func(s string) string {
		line, _, _ := strings.Cut(m.sanitize(s), "\n")
		return line
	}
	if o.Status == agentdomain.StatusNotRun {
		o.NotRun = agentdomain.NotRunReason(m.sanitize(string(o.NotRun)))
	}
	text, how := summary(o, firstLine)
	if o.Status == agentdomain.StatusRejected {
		text = "rejected: " + m.sanitize(strings.TrimRight(o.Reason(), "\n"))
	}
	shown, earlier := commandOutput(o), 0
	for i, line := range shown {
		shown[i] = expandTabs(m.sanitize(line))
	}
	total := printedLines(o, len(shown))
	ok := succeeded(o)
	if ok {
		text += separator + lineCount(total)
	}
	if ok && m.cfg.Verbosity == VerbosityMinimal {
		m.commitOutput(text, how, shownOutput{onlyDrawn: true})
		return
	}
	if ok && m.cfg.Verbosity != VerbosityVerbose {
		shown = nil
	} else if len(shown) > shownOutputLines {
		earlier = total - shownOutputLines
		shown = shown[len(shown)-shownOutputLines:]
	}
	output := shownOutput{earlier: earlier, lines: shown}
	if len(shown) > 0 {
		output.saved, output.hidden = o.SavedPath, o.Hidden
	}
	m.commitOutput(text, how, output)
}

func (m *model) shortFolders(text string) string {
	skills := foldersShortened(instructions.SkillsFolder(m.home), instructions.SkillsFolder(m.cfg.Root), instructions.SkillsFolder(""), m.home)
	agents := foldersShortened(instructions.AgentsFolder(m.home), instructions.AgentsFolder(m.cfg.Root), instructions.AgentsFolder(""), m.home)
	return agents.Replace(skills.Replace(text))
}

func (m *model) commitEnd(end agentdomain.RunEnd) {
	m.commitEndReason(end)
	if line := agentdomain.UnaskedLine(end.Unasked); line != "" {
		m.commitNote(line, asDetail)
	}
	if line := end.CheckFiles.Line(); line != "" {
		m.commitWarning(m.sanitize(line))
	}
}

func (m *model) commitEndReason(end agentdomain.RunEnd) {
	m.resume = ""
	if end.Reason == agentdomain.EndCancelled || end.Reason == agentdomain.EndLimit {
		m.resume = suggestContinue
	}
	message := m.outside().holding(append(agentdomain.TerminalWays.Hints(), end.Own...), end.Message)
	switch end.Reason {
	case agentdomain.EndFinished:
		return
	case agentdomain.EndCancelled:
		m.commitWarning("stopped")
		if end.Unsaved != "" {
			m.commitError("error: " + m.outside().holding(end.Own, end.Unsaved))
		}
	case agentdomain.EndLimit:
		text := "stopped at a limit (" + m.sanitize(string(end.Limit)) + ")"
		if message != "" {
			text += ": " + message
		}
		m.commitWarning(text)
	default:
		text := "error (" + end.Reason.String() + ")"
		if end.Reason == agentdomain.EndError || end.Reason == agentdomain.EndCompactionFailed {
			text = "error"
		}
		if message != "" {
			text += ": " + message
		}
		m.commitError(text)
	}
}

func hiddenText(n int) string {
	return agentdomain.CountOf(n, "hidden character", "hidden characters") + " removed or shown escaped"
}

func (m *model) commitHidden(n int) {
	if n == 0 {
		return
	}
	m.commitNote(hiddenText(n), asDetail)
}
