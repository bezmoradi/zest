package tui

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (m *model) sanitize(text string) string {
	return m.cfg.Sanitizer.Sanitize(text)
}

func (m *model) prose(text string) string {
	return m.cfg.Sanitizer.Prose(text)
}

func (m *model) reveal(text string) string {
	return m.cfg.Sanitizer.Reveal(text)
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

func (m *model) revealLine(text string) string {
	return m.cfg.Sanitizer.RevealLine(text)
}

func (m *model) onEvent(ev agentdomain.Event) tea.Cmd {
	m.noteNews(ev.Kind)
	if m.builderEvent(ev) {
		return nil
	}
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
		m.onRefused(ev.CallID, ev.Action)
	case agentdomain.EventDecision:
		if !ev.Decision.Allowed && ev.Decision.Source != permission.SourceCancelled {
			m.showCall(ev.CallID)
			m.commitDenied(ev.Decision, m.blockedCalls[ev.CallID])
		}
		delete(m.blockedCalls, ev.CallID)
		m.offerDefaults()
	case agentdomain.EventActionResult:
		defer m.commitAfterHooks(ev.CallID)
		if ev.Outcome.Status == agentdomain.StatusNotRun || ev.Outcome.Status == agentdomain.StatusCancelled {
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
			return nil
		}
		if m.takeMCPResult(ev.CallID, ev.Outcome) {
			return nil
		}
		m.commitResult(ev.Outcome)
	case agentdomain.EventUsage:
		m.usage = m.usage.Add(ev.Usage)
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
		if _, held := m.afterHooks[ev.CallID]; held && ev.CallID != "" {
			text := m.sanitize(m.shortFolders(ev.Text))
			m.afterHooks[ev.CallID] = append(m.afterHooks[ev.CallID], func() { m.commitNotice(text) })
			break
		}
		if len(ev.Notice) > 0 {
			m.commitNoticeParts(ev.Notice)
			break
		}
		m.commitNotice(m.sanitize(m.shortFolders(ev.Text)))
	case agentdomain.EventWaiting:
		if m.run != nil {
			if wait := agentdomain.NewRetryWait(ev.Wait); wait.Until.After(m.run.waiting.Until) {
				m.run.waiting = wait
			}
		}
	case agentdomain.EventOutputLimitContinue:
		m.commitNotice(ev.Continue.Notice())
	case agentdomain.EventReview:
		m.onReviewProgress(ev.Review)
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
	if len(renderBlocks(blocks, m.th, max(m.width-2, 1), true)) <= room {
		return
	}
	for _, b := range blocks[:settled] {
		m.commitAnswerPart(b, live.doneBlocks == 0)
		live.doneBlocks++
	}
	for _, line := range raw[:starts[settled]] {
		live.done += len(line) + 1
	}
	live.shown = liveRender{}
}

func (m *model) commitAnswerPart(b mdBlock, first bool) {
	m.commit(func() string {
		return "\n" + strings.Join(m.answerGutter(first, b.render(m.th, max(m.width-2, 1))), "\n")
	})
}

func (m *model) answerGutter(first bool, lines []string) []string {
	lead := span{"  ", m.th.plain}
	if first {
		lead = span{glyphAssistant + " ", m.th.assistant}
		if opensIndented(lines) {
			return append([]string{spans(span{glyphAssistant, m.th.assistant})}, gutter(span{"  ", m.th.plain}, "  ", lines, m.th.plain)...)
		}
	}
	return gutter(lead, "  ", lines, m.th.plain)
}

func opensIndented(lines []string) bool {
	return len(lines) > 0 && strings.HasPrefix(ansi.Strip(lines[0]), " ")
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
	notices := append([]string(nil), m.cfg.Notices...)
	m.commit(func() string {
		return strings.Join(inMargin([]span{{"Zest", m.th.accent}, {" " + version, m.th.muted}}, m.width), "\n")
	})
	for _, notice := range notices {
		m.commitNotice(notice)
	}
}

func (m *model) commitUser(text string) {
	text = strings.TrimRightFunc(text, unicode.IsSpace)
	clean := m.prose(text)
	m.commit(func() string {
		lines := wrapLines(clean, m.width-2)
		return "\n" + strings.Join(gutter(span{glyphUser + " ", m.th.user}, "  ", lines, m.th.strong), "\n")
	})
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
	m.commit(func() string {
		lines := renderBlocks(rest, m.th, max(m.width-2, 1), true)
		if mark != "" {
			lines = append(lines, spans(span{mark, m.th.warning}))
		}
		return "\n" + strings.Join(m.answerGutter(skip == 0, lines), "\n")
	})
}

func (m *model) commitCommand(command string) {
	m.commitExact(func(add addLine) { m.addCommand(add, command) })
}

type addLine = func(lead span, text string, style lipgloss.Style)

func (m *model) commitExact(draw func(add addLine)) {
	m.commit(func() string {
		var lines []string
		draw(func(lead span, text string, style lipgloss.Style) {
			for _, l := range m.exactLines(lead, text, style) {
				lines = append(lines, spans(append([]span{l.lead}, l.parts...)...))
			}
		})
		return strings.Join(lines, "\n")
	})
}

func (m *model) commitAfterHooks(callID string) {
	for _, commit := range m.afterHooks[callID] {
		commit()
	}
	delete(m.afterHooks, callID)
}

func (m *model) commitDenied(d permission.Decision, blockShown bool) {
	text := "denied (" + m.sanitize(string(d.Source)) + ")"
	if d.Detail != "" && d.Source != permission.SourceHook && !blockShown {
		text += ": " + m.sanitize(d.Detail)
	}
	m.commit(func() string {
		lines := wrapLines(text, m.width-4)
		return strings.Join(gutter(span{"  " + glyphError + " ", m.th.danger.Bold(true)}, "    ", lines, m.th.danger), "\n")
	})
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
	text, kind := summary(o, firstLine)
	if o.Status == agentdomain.StatusRejected {
		text = "rejected: " + m.sanitize(strings.TrimRight(o.Reason(), "\n"))
	}
	output := commandOutput(o)
	for i, line := range output {
		output[i] = expandTabs(m.sanitize(line))
	}
	total := printedLines(o, len(output))
	shown, earlier := output, 0
	ok := succeeded(o)
	if ok && m.cfg.Verbosity == VerbosityMinimal {
		return
	}
	if ok {
		text += separator + lineCount(total)
	}
	if ok && m.cfg.Verbosity != VerbosityVerbose {
		shown = nil
	} else if len(shown) > shownOutputLines {
		earlier = total - shownOutputLines
		shown = shown[len(shown)-shownOutputLines:]
	}
	hidden := 0
	if len(shown) > 0 {
		hidden = o.Hidden
	}
	m.commit(func() string {
		th := m.th
		style := th.success
		switch kind {
		case "bad":
			style = th.danger
		case "warn":
			style = th.warning
		}
		lead := span{"  " + glyphResult + " ", th.muted}
		lines := gutter(lead, "    ", wrapLines(text, m.width-4), style)
		if earlier > 0 {
			lines = append(lines, spans(span{"    ", th.plain}, span{agentdomain.CountOf(earlier, "earlier line", "earlier lines"), th.muted}))
		}
		for _, line := range shown {
			lines = append(lines, spans(span{"    ", th.plain}, span{fit(line, m.width-4), th.faint}))
		}
		if len(shown) > 0 && o.SavedPath != "" {
			lines = append(lines, barred("    ", wrapSpans([]span{{"saved in full in ", th.muted}, {m.reveal(shortPath(o.SavedPath, m.home)), th.plain}}, m.width-4))...)
		}
		if hidden > 0 {
			lines = append(lines, barred("    ", wrapSpans([]span{{hiddenText(hidden), th.muted}}, m.width-4))...)
		}
		return strings.Join(lines, "\n")
	})
}

func (m *model) shortFolders(text string) string {
	skills := foldersShortened(instructions.SkillsFolder(m.home), instructions.SkillsFolder(m.cfg.Root), instructions.SkillsFolder(""), m.home)
	agents := foldersShortened(instructions.AgentsFolder(m.home), instructions.AgentsFolder(m.cfg.Root), instructions.AgentsFolder(""), m.home)
	return agents.Replace(skills.Replace(text))
}

func (m *model) commitNotice(text string) {
	m.commit(func() string { return strings.Join(m.noticeLines(text), "\n") })
}

func (m *model) commitNoticeParts(parts []agentdomain.NoticePart) {
	texts := make([]string, len(parts))
	for i, p := range parts {
		texts[i] = m.sanitize(m.shortFolders(p.Text))
	}
	m.commit(func() string {
		shown := make([]span, len(parts))
		for i, p := range parts {
			shown[i] = span{texts[i], m.th.plain}
			if p.Command {
				shown[i].style = m.th.accent
			}
		}
		return strings.Join(m.noticeLines(spans(shown...)), "\n")
	})
}

func (m *model) noticeLines(text string) []string {
	return gutter(span{glyphNotice + " ", m.th.warning.Bold(true)}, "  ", wrapLines(text, m.width-2), m.th.plain)
}

func (m *model) commitEnd(end agentdomain.RunEnd) {
	m.commitEndReason(end)
	if line := agentdomain.UnaskedLine(end.Unasked); line != "" {
		m.commitInfo([]span{{line, m.th.muted}})
	}
	if line := end.CheckFiles.Line(); line != "" {
		m.commitNotice(m.sanitize(line))
	}
}

func (m *model) commitEndReason(end agentdomain.RunEnd) {
	m.resume = ""
	if end.Reason == agentdomain.EndCancelled || end.Reason == agentdomain.EndLimit {
		m.resume = suggestContinue
	}
	message := m.sanitize(end.Message)
	switch end.Reason {
	case agentdomain.EndFinished:
		return
	case agentdomain.EndCancelled:
		m.commit(func() string {
			return spans(span{glyphNotice + " ", m.th.warning.Bold(true)}, span{"stopped", m.th.warning})
		})
		if end.Unsaved != "" {
			m.commitError("error: " + m.sanitize(end.Unsaved))
		}
	case agentdomain.EndLimit:
		text := "stopped at a limit (" + m.sanitize(string(end.Limit)) + ")"
		if message != "" {
			text += ": " + message
		}
		m.commit(func() string {
			lines := wrapLines(text, m.width-2)
			return strings.Join(gutter(span{glyphNotice + " ", m.th.warning.Bold(true)}, "  ", lines, m.th.warning), "\n")
		})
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

func (m *model) commitDone(lines ...[]span) {
	m.commit(func() string {
		out := make([]string, 0, len(lines))
		for i, parts := range lines {
			lead := span{"  ", m.th.plain}
			if i == 0 {
				lead = span{glyphDone + " ", m.th.success.Bold(true)}
			}
			out = append(out, gutter(lead, "  ", wrapSpans(parts, m.width-2), m.th.plain)...)
		}
		return strings.Join(out, "\n")
	})
}

func (m *model) commitRefused(parts ...span) {
	m.using = ""
	m.commit(func() string {
		lines := wrapSpans(parts, m.width-2)
		return strings.Join(gutter(span{glyphError + " ", m.th.danger.Bold(true)}, "  ", lines, m.th.plain), "\n")
	})
}

func (m *model) commitUsage(text string) {
	m.commitRefused(span{text, m.th.danger})
}

func (m *model) commitInfo(lines ...[]span) {
	m.commit(func() string {
		var out []string
		for _, parts := range lines {
			for _, row := range wrapSpans(parts, m.width-2) {
				out = append(out, "  "+row)
			}
		}
		return strings.Join(out, "\n")
	})
}

func hiddenText(n int) string {
	return agentdomain.CountOf(n, "hidden character", "hidden characters") + " removed or shown escaped"
}

func (m *model) commitHidden(n int) {
	if n == 0 {
		return
	}
	m.commit(func() string {
		return strings.Join(barred("  ", wrapSpans([]span{{hiddenText(n), m.th.muted}}, m.width-2)), "\n")
	})
}
