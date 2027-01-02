package tui

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	hintReturned  = "the run didn't finish, so the queued %s back in the input"
	chipLabelHead = "[pasted text"
	betweenTexts  = "\n\n"
	everyCommand  = "/"
)

var keySequence = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|O[ -~])")

var hintLargeCleared = fmt.Sprintf("text over %d MiB is gone once cleared: Up doesn't bring it back", largePasteBytes>>20)

type queuedPrompt struct {
	shown  string
	text   string
	att    attached
	pastes []pastedText
	own    agentdomain.OwnCommand
}

type pastedText struct {
	label  string
	text   string
	image  *conversation.Image
	number int
}

type draft struct {
	text   string
	chips  []pastedText
	paths  []string
	named  []pastedText
	run    int
	loaded *loadedPrompt
	cut    bool
}

type historyMsg struct {
	prompts []session.PastPrompt
	err     error
}

func (m *model) menuItems() []slashCommand {
	if m.approval != nil || m.quitting || m.opening != nil {
		return nil
	}
	typed := m.input.Value()
	if !strings.HasPrefix(typed, "/") || typed == m.menuClosed {
		return nil
	}
	if m.typesAgent() {
		return m.agentsNamed(typed)
	}
	if strings.HasPrefix(typed, reviewPrefix) {
		return reviewChoices(typed)
	}
	if strings.ContainsFunc(typed, unicode.IsSpace) {
		return nil
	}
	var items []slashCommand
	if typed == everyCommand {
		items = slices.Clone(m.menuUsed)
	}
	for _, c := range listedCommands {
		if c.matches(typed) {
			items = append(items, c)
		}
	}
	for _, s := range suggestedSettings(typed[1:]) {
		if m.hasSetting(s) {
			items = append(items, m.settingItem(s))
		}
	}
	for _, c := range slices.Concat(m.skillItems(), m.otherCommandItems(), m.agentItems()) {
		if c.matches(typed) {
			items = append(items, c)
		}
	}
	if len(items) == 1 && items[0].name() == typed {
		return nil
	}
	return items
}

func (m *model) typesAgent() bool {
	name, ok := strings.CutPrefix(m.input.Value(), agentPrefix)
	return ok && !strings.ContainsFunc(name, unicode.IsSpace)
}

func (m *model) syncMenu() {
	typed := m.input.Value()
	if typed == m.menuFor {
		return
	}
	if typed == everyCommand {
		m.menuUsed = m.mostUsed()
	}
	items := m.menuItems()
	switch {
	case len(items) > 0:
		named := slices.IndexFunc(items, func(c slashCommand) bool { return c.name() == typed })
		m.menuFor, m.menuSel, m.menuTop = typed, max(named, 0), 0
		if !slices.ContainsFunc(items, func(c slashCommand) bool { return c.setting != nil && c.setting.kind == settingTheme }) {
			return
		}
	case !strings.HasPrefix(typed, "/theme "):
		m.menuFor = ""
		return
	}
	err := m.refreshThemeNames()
	if err == nil {
		m.themesFailed = ""
		return
	}
	if err.Error() != m.themesFailed {
		m.themesFailed = err.Error()
		m.commitFailure(err, "")
	}
}

func (m *model) menuKey(stroke string, action screen.KeyAction, items []slashCommand) (tea.Cmd, bool) {
	m.menuSel = min(m.menuSel, len(items)-1)
	if pick, ok := moved(stroke, m.menuSel, len(items)); ok {
		m.menuSel = pick
		return nil, true
	}
	switch stroke {
	case "tab":
		m.putIn(items[m.menuSel])
	case "esc":
		if m.aside != nil {
			return m.escape(), true
		}
		m.menuClosed = m.input.Value()
	case "enter":
		if items[m.menuSel].needsArgument() {
			m.putIn(items[m.menuSel])
			break
		}
		m.setInput(items[m.menuSel].fill)
		return m.submit(false), true
	default:
		if action != screen.QueuePrompt || !items[m.menuSel].needsArgument() {
			return nil, false
		}
		m.putIn(items[m.menuSel])
	}
	return nil, true
}

func (m *model) menuLines(items []slashCommand, room int) []string {
	var lines []string
	l := m.menuList(items)
	if l.roomy(room - 1) {
		lines = append(lines, "")
		room--
	}
	lines = append(lines, l.lines(room)...)
	m.menuTop = l.top
	return lines
}

func (m *model) menuList(items []slashCommand) *list {
	l := &list{th: m.th.inList(), width: m.width, pick: m.menuSel, top: m.menuTop, cut: true}
	for _, c := range slices.Concat(listedCommands, m.skillItems(), m.otherCommandItems(), m.agentItems()) {
		l.measured = append(l.measured, c.menuRow(m.cfg.Display.Keys))
	}
	titled := slices.ContainsFunc(items, func(c slashCommand) bool { return c.skill || c.used || c.agent || c.other }) && !m.typesAgent()
	for _, c := range items {
		row := c.menuRow(m.cfg.Display.Keys)
		if titled {
			row.Group = c.group()
		}
		l.rows = append(l.rows, row)
	}
	room := l.table().textRoom()
	for i, c := range items {
		var when []screen.Value
		left := room
		if m.waitsNow(c) {
			until := afterRun
			if m.run == nil {
				until = afterBuilder
			}
			when = details(until)
			left -= cellWidth(until)
		}
		if c.skill || c.agent {
			l.rows[i].Text = []screen.Value{exactly(screen.Muted, skillAbout(c.about, left))}
		}
		l.rows[i].Text = append(when, l.rows[i].Text...)
	}
	return l
}

func (c slashCommand) menuRow(keys screen.Shortcuts) screen.Record {
	return screen.Record{Name: c.shown(), Text: details(c.aboutWith(keys))}
}

func (m *model) putIn(c slashCommand) {
	m.setInput(c.tabFill())
}

func (m *model) entersInput(c slashCommand) func() tea.Cmd {
	return func() tea.Cmd {
		m.freeInput()
		m.putIn(c)
		return nil
	}
}

func (m *model) startable(does actions, rows []screen.Record, items []slashCommand) []screen.Record {
	for i, row := range rows {
		if at := slices.IndexFunc(items, func(c slashCommand) bool { return c.ownName() == row.Name }); at >= 0 {
			rows[i].Action = does.named("type", m.entersInput(items[at]))
		}
	}
	return rows
}

func (m *model) setInput(text string) {
	kept, rest := cutLines(text, inputMaxLines)
	m.input.SetValue(inputForm.Replace(kept))
	m.input.MoveToEnd()
	if rest != "" {
		m.insertRest(rest)
	}
}

func (m *model) loadHistory() tea.Cmd {
	sessions, root, limit := m.sessions, m.cfg.Root, m.cfg.PromptHistory
	if limit == 0 {
		return nil
	}
	m.historyComes = true
	return func() tea.Msg {
		prompts, err := sessions.Prompts(root, limit)
		return historyMsg{prompts: prompts, err: err}
	}
}

func (m *model) loadRaisedHistory() tea.Cmd {
	if !m.historyDue {
		return nil
	}
	m.historyDue = false
	return m.loadHistory()
}

func (m *model) recallLater() bool {
	if !m.historyComes {
		return false
	}
	m.upsOn = m.input.Value()
	m.ups = m.upsBefore + 1
	return true
}

func (m *model) recallWaiting() tea.Cmd {
	ups := m.ups
	m.ups = 0
	if !m.typing() || len(m.typed)+len(m.waiting.keys) > 0 || m.input.Value() != m.upsOn {
		return nil
	}
	var cmds []tea.Cmd
	for range ups {
		cmd, _ := m.recall(true)
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

func (m *model) onHistory(msg historyMsg) {
	m.historyComes = false
	if msg.err != nil {
		m.commitError("couldn't read the prompt history: " + m.errorText(msg.err))
		return
	}
	loaded := msg.prompts
	if known := slices.IndexFunc(loaded, func(p session.PastPrompt) bool { return m.recalls(p.Places) }); known >= 0 {
		loaded = loaded[:known]
	}
	for i := range loaded {
		loaded[i].Text = m.cfg.HideKeys(loaded[i].Text)
	}
	if n := len(loaded); n > 0 && len(m.history) > 0 && loaded[n-1].Text == m.history[0].text && loaded[n-1].Command != m.history[0].message {
		m.history[0].addPlaces(loaded[n-1].Places)
		loaded = loaded[:n-1]
	}
	past := make([]pastPrompt, 0, len(loaded)+len(m.history))
	for _, p := range loaded {
		past = append(past, pastPrompt{text: p.Text, message: !p.Command, paths: p.Paths, places: p.Places, old: true})
	}
	m.giveImages(past)
	m.history = append(past, m.history...)
	m.trimHistory()
}

func (m *model) recalls(places []session.PromptPlace) bool {
	return slices.ContainsFunc(m.history, func(p pastPrompt) bool {
		return slices.ContainsFunc(p.places, func(place session.PromptPlace) bool { return slices.Contains(places, place) })
	})
}

func (m *model) trimHistory() {
	if extra := len(m.history) - m.cfg.PromptHistory; extra > 0 {
		m.history = slices.Delete(m.history, 0, extra)
	}
	m.histPos = min(m.histPos, len(m.history))
}

func (m *model) remember(text string) {
	m.rememberPrompt(pastPrompt{text: text})
}

func sentMessage(text string, att attached) pastPrompt {
	return pastPrompt{text: text, message: true, chips: att.chips, unlabeled: att.byPath, paths: conversation.ImagePaths(att.images)}
}

func (m *model) rememberPrompt(prompt pastPrompt) {
	if m.cfg.PromptHistory == 0 || strings.TrimSpace(prompt.text) == "" {
		return
	}
	if last := len(m.history) - 1; last >= 0 && m.history[last].text == prompt.text {
		prompt.addPlaces(m.history[last].places)
		m.history[last] = prompt
		return
	}
	m.history = append(m.history, prompt)
	if m.histPos > 0 {
		m.histPos++
	}
	if m.aside != nil && m.aside.histPos > 0 {
		m.aside.histPos++
	}
	m.trimHistory()
}

func (m *model) emptyInput() {
	m.input.Reset()
	m.pastes, m.loaded = nil, nil
	m.forgetRecalled()
}

func (m *model) forgetRecalled() {
	m.histPos = 0
	m.recalled, m.recalledPaths, m.recalledNamed = "", nil, nil
}

func (m *model) setRecalled(text string, paths []string, named []pastedText) {
	m.setInput(text)
	m.loaded = nil
	m.recalled, m.recalledPaths, m.recalledNamed = m.input.Value(), paths, named
	m.at.closed, m.words.closed = m.recalled, m.recalled
}

func (m *model) inputDrafts() []draft {
	return m.draftsOf(m.inputNow())
}

func (m *model) draftsOf(s inputState) []draft {
	text := typedForm.Replace(s.value)
	if text == "" || s.showsPastPrompt() {
		return nil
	}
	d := draft{text: text, chips: s.pastes, paths: s.promptPaths(text), loaded: s.loaded}
	d.named = m.stillNamed(s.recalledNamed, d.paths)
	if m.run != nil {
		d.run = m.runs
	}
	return []draft{d}
}

func (m *model) draftsElsewhere() []draft {
	return slices.Concat(m.drafts, m.cleared, m.asideDrafts())
}

func (m *model) putDraftAway() {
	m.drafts = append(m.drafts, m.inputDrafts()...)
}

func (m *model) clearDraft() tea.Cmd {
	if len(m.expandPastes(m.input.Value())) >= largePasteBytes {
		m.emptyInput()
		return tea.Batch(releaseMemory, m.setHint(hintLargeCleared, false))
	}
	m.cleared = m.inputDrafts()
	m.emptyInput()
	return nil
}

func (m *model) backToDraft() {
	edited := m.inputDrafts()
	m.emptyInput()
	if last := len(m.drafts) - 1; last >= 0 {
		d := m.drafts[last]
		m.drafts = slices.Delete(m.drafts, last, last+1)
		m.showDraft(d)
	}
	m.drafts = append(m.drafts, edited...)
}

func (m *model) showDraft(d draft) {
	m.pastes = d.chips
	m.setRecalled(d.text, d.paths, d.named)
	m.loaded = d.loaded
}

func (m *model) draftsOfRun() []draft {
	var of, others []draft
	for _, d := range m.drafts {
		if d.run == m.runs {
			of = append(of, d)
		} else {
			others = append(others, d)
		}
	}
	m.drafts = others
	return of
}

func (m *model) showsPastPrompt() bool {
	return m.inputNow().showsPastPrompt()
}

func (s inputState) showsPastPrompt() bool {
	return s.histPos > 0 && s.value == s.recalled
}

func (m *model) recall(older bool) (tea.Cmd, bool) {
	if older && m.histPos == 0 && m.input.Value() == "" && len(m.cleared) > 0 {
		m.showDraft(m.cleared[0])
		m.cleared = nil
		return nil, true
	}
	pos := m.histPos - 1
	if older {
		pos = m.histPos + 1
	}
	if !older && m.histPos == 0 && m.input.Value() == "" && len(m.drafts) > 0 {
		pos = 0
	}
	if pos < 0 || pos > len(m.history) {
		return nil, false
	}
	if pos == 0 {
		m.backToDraft()
		return nil, true
	}
	recalled := &m.history[len(m.history)-pos]
	prompt := *recalled
	if recalled.old {
		m.warnHiddenEarlier(recalled.text)
		recalled.old = false
	}
	return m.lookUpPictures([]pictureLookup{{text: prompt.text, unlabeled: prompt.unlabeled}}, func(found []stillNamed) tea.Cmd {
		return m.showPastPrompt(prompt, pos, older, found[0])
	}), true
}

func (m *model) showPastPrompt(prompt pastPrompt, pos int, older bool, found stillNamed) tea.Cmd {
	m.putDraftAway()
	m.histPos = pos
	m.pastes = slices.Clone(prompt.chips)
	paths := found.paths
	if len(prompt.unlabeled) == 0 {
		paths = prompt.paths
	}
	text := m.withGone(prompt.text, prompt.unlabeled, found.gone)
	if prompt.message {
		text = m.asMessage(text)
	}
	m.setRecalled(text, paths, prompt.unlabeled)
	m.menuClosed = m.recalled
	if older && m.input.LineCount() > 1 {
		m.input.MoveToBegin()
	}
	return m.missingImage(prompt.text)
}

func (m *model) onFirstRow() bool {
	return m.input.Line() == 0 && m.input.LineInfo().RowOffset == 0
}

func (m *model) onLastRow() bool {
	info := m.input.LineInfo()
	return m.input.Line() == m.input.LineCount()-1 && info.RowOffset == info.Height-1
}

func (m *model) queuePrompt(shown, text string, att attached) {
	m.queued = append(m.queued, queuedPrompt{shown: shown, text: text, att: att, pastes: m.pastedInto(shown)})
	m.emptyInput()
	m.clearHint()
}

func (m *model) pastedInto(text string) []pastedText {
	var pastes []pastedText
	for _, p := range m.pastes {
		if p.image == nil && strings.Contains(text, p.label) {
			pastes = append(pastes, p)
		}
	}
	return pastes
}

func (m *model) takeBack() tea.Cmd {
	last := m.queued[len(m.queued)-1]
	return m.lookUpPictures([]pictureLookup{last.lookup()}, func(found []stillNamed) tea.Cmd {
		m.queued = m.queued[:len(m.queued)-1]
		m.pastes = nil
		text := m.restoreQueued(last, "", found[0])
		if !last.isOwn() {
			text = m.asMessage(text)
		}
		m.setRecalled(text, found[0].paths, last.att.byPath)
		return nil
	})
}

func (q queuedPrompt) lookup() pictureLookup {
	return pictureLookup{text: q.shown, unlabeled: q.att.byPath}
}

func (m *model) restoreQueued(q queuedPrompt, around string, found stillNamed) string {
	text := q.shown
	for _, p := range q.pastes {
		label := freePasteLabel(p.text, func(label string) bool {
			return strings.Contains(around, label) || m.chipTaken(label) || (label != p.label && strings.Contains(text, label))
		})
		text = strings.ReplaceAll(text, p.label, label)
		m.pastes = append(m.pastes, pastedText{label: label, text: p.text})
	}
	m.attachChips(q.att.chips)
	return m.withGone(text, q.att.byPath, found.gone)
}

func (m *model) afterRun(finished bool) tea.Cmd {
	since := m.lastStarted
	m.lastStarted = time.Time{}
	m.unsteered()
	if len(m.queued) == 0 || m.quitting {
		return nil
	}
	if finished {
		next := m.queued[0]
		m.queued = m.queued[1:]
		if next.isOwn() && m.builderAtWork() {
			m.queued = append([]queuedPrompt{next}, m.queued...)
			return nil
		}
		if next.isOwn() {
			return m.runOwnCommand(next.shown, next.own)
		}
		cmd := m.startRun(next.shown, next.text, next.att)
		if m.run != nil && !since.IsZero() {
			m.run.started = since
		}
		return cmd
	}
	lookups := make([]pictureLookup, 0, len(m.queued))
	for _, q := range m.queued {
		lookups = append(lookups, q.lookup())
	}
	return m.lookUpPictures(lookups, m.giveQueueBack)
}

func (m *model) giveQueueBack(found []stillNamed) tea.Cmd {
	m.leaveCommand()
	m.leavePastPrompt()
	drafts := m.draftsOfRun()
	own := m.ownDraftsBack(drafts)
	drafts = slices.DeleteFunc(drafts, ownDraft)
	for _, d := range drafts {
		m.attachChips(d.chips)
	}
	texts := make([]string, 0, len(m.queued)+len(drafts)+1)
	var paths []string
	var named []pastedText
	returned := 0
	for i, q := range m.queued {
		if q.isOwn() {
			continue
		}
		returned++
		texts = append(texts, m.restoreQueued(q, strings.Join(texts, betweenTexts), found[i]))
		paths = append(paths, found[i].paths...)
		named = append(named, q.att.byPath...)
	}
	for _, d := range append(drafts, m.inputDrafts()...) {
		texts = append(texts, d.text)
		paths = append(paths, d.paths...)
		named = append(named, d.named...)
	}
	m.queued, m.drafts = nil, append(m.drafts, own...)
	if len(texts) == 0 {
		m.backToDraft()
		return m.setHint(returnedHint("command is", len(own)-1), true)
	}
	m.setRecalled(m.asMessage(strings.Join(texts, betweenTexts)), paths, named)
	back := "prompt is"
	switch {
	case returned == 0:
		return m.setHint(hintNotRun+moreWaiting(len(own)), true)
	case returned > 1:
		back = "prompts are"
	}
	return m.setHint(returnedHint(back, len(own)), true)
}

func (m *model) leavePastPrompt() {
	if m.showsPastPrompt() {
		m.emptyInput()
	}
	m.histPos = 0
}

func pastedForm(text string) string {
	text = unixLineEndings(text)
	if !strings.ContainsFunc(text, droppedControl) {
		return text
	}
	return strings.Map(func(r rune) rune {
		if droppedControl(r) {
			return -1
		}
		return r
	}, keySequence.ReplaceAllString(text, ""))
}

func droppedControl(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\t'
}

func unixLineEndings(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

func (m *model) paste(text string) bool {
	lines := pastedLines(text)
	if m.fits(text) && lines <= m.cfg.Display.PasteChipLines && utf8.RuneCountInString(text) <= m.cfg.Display.PasteChipChars {
		return false
	}
	m.input.DeleteSelection()
	m.prunePastes()
	m.insertChip(text, m.chipTaken)
	return true
}

func pastedLines(text string) int {
	return strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
}

func freePasteLabel(text string, taken func(string) bool) string {
	count := agentdomain.CountOf(pastedLines(text), "line", "lines")
	label := chipLabelHead + ", " + count + "]"
	for n := 2; taken(label); n++ {
		label = fmt.Sprintf("%s %d, %s]", chipLabelHead, n, count)
	}
	return label
}

func (m *model) prunePastes() {
	shown := m.input.Value()
	broken := m.brokenChips()
	kept := m.pastes[:0]
	for _, p := range m.pastes {
		if strings.Contains(shown, p.label) || hasLabel(broken, p.label) {
			kept = append(kept, p)
		}
	}
	clear(m.pastes[len(kept):])
	m.pastes = kept
}

func (p pastedText) labelRemains(text string) bool {
	split := ","
	if p.image != nil {
		split = ":"
	}
	head, tail, _ := strings.Cut(p.label, split)
	return strings.Contains(text, head+split) || strings.Contains(text, tail)
}

func (p pastedText) leftOut() string {
	what := "the pasted text"
	if p.image != nil {
		what = fmt.Sprintf("image %d", p.number)
	}
	return what + " isn't sent: its label in the prompt was changed"
}

func (m *model) brokenChips() []pastedText {
	rest := m.input.Value()
	for _, p := range m.pastes {
		rest = strings.ReplaceAll(rest, p.label, "")
	}
	var broken []pastedText
	for _, p := range m.pastes {
		if !strings.Contains(m.input.Value(), p.label) && p.labelRemains(rest) {
			broken = append(broken, p)
		}
	}
	return broken
}

func releaseMemory() tea.Msg {
	debug.FreeOSMemory()
	return nil
}

func (m *model) chipTaken(label string) bool {
	if strings.Contains(m.input.Value(), label) || hasLabel(m.pastes, label) {
		return true
	}
	return slices.ContainsFunc(m.draftsElsewhere(), func(d draft) bool { return hasLabel(d.chips, label) })
}

func (m *model) expandPastes(text string) string {
	if len(m.pastes) == 0 {
		return text
	}
	pairs := make([]string, 0, 2*len(m.pastes))
	for _, p := range m.pastes {
		pairs = append(pairs, p.label, p.text)
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

type chipSpot struct {
	start, end int
}

func (m *model) inputLine() ([]rune, int) {
	lines := strings.Split(m.input.Value(), "\n")
	row := m.input.Line()
	if row >= len(lines) {
		return nil, 0
	}
	line := []rune(lines[row])
	return line, min(m.input.Column(), len(line))
}

func (m *model) chipAt(line []rune, at int) (chipSpot, bool) {
	for _, p := range m.pastes {
		if start, size, ok := unitAround(line, []rune(p.label), at); ok {
			return chipSpot{start: start, end: start + size}, true
		}
	}
	return chipSpot{}, false
}

func (m *model) deleteUnit(backward bool) bool {
	if m.input.HasSelection() {
		return false
	}
	line, at := m.inputLine()
	if backward {
		at--
	}
	if at < 0 || at >= len(line) {
		return false
	}
	if chip, ok := m.chipAt(line, at); ok {
		m.deleteRunes(chip.start, chip.end-chip.start)
		m.prunePastes()
		return true
	}
	start, size, ok := cellUnitAround(line, at)
	if !ok {
		start, size, ok = letterAround(string(line), at)
		ok = ok || !backward
	}
	if ok {
		m.deleteRunes(start, size)
	}
	return ok
}

func (m *model) deleteWord(backward bool) bool {
	line, cursor := m.inputLine()
	if m.input.HasSelection() || len(m.pastes) == 0 {
		return false
	}
	step, next := 1, 0
	if backward {
		step, next = -1, -1
	}
	inside := func(at int) bool { return at+next >= 0 && at+next < len(line) }
	at := cursor
	for inside(at) && unicode.IsSpace(line[at+next]) {
		at += step
	}
	if !inside(at) {
		return false
	}
	start, end := min(at, cursor), max(at, cursor)
	if chip, ok := m.chipAt(line, at+next); ok {
		m.deleteRunes(min(start, chip.start), max(end, chip.end)-min(start, chip.start))
		m.prunePastes()
		return true
	}
	for inside(at) && !unicode.IsSpace(line[at+next]) {
		if _, ok := m.chipAt(line, at+next); ok {
			break
		}
		at += step
	}
	start, end = min(at, cursor), max(at, cursor)
	m.deleteRunes(start, end-start)
	return true
}

func (m *model) leaveChip(backward bool) {
	line, at := m.inputLine()
	chip, ok := m.chipAt(line, at)
	if !ok || at == chip.start || m.input.HasSelection() {
		return
	}
	if backward {
		m.input.SetCursorColumn(chip.end)
		return
	}
	m.input.SetCursorColumn(chip.start)
}

func (m *model) deleteRunes(start, size int) {
	m.input.SetCursorColumn(start + size)
	line, at := m.inputLine()
	if at <= start {
		return
	}
	kept := string(line[:start])
	m.updateInput(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m.input.InsertString(kept)
}

func unitAround(line, unit []rune, at int) (int, int, bool) {
	for start := max(at-len(unit)+1, 0); start <= at && start+len(unit) <= len(line); start++ {
		if slices.Equal(line[start:start+len(unit)], unit) {
			return start, len(unit), true
		}
	}
	return 0, 0, false
}

func cellUnitAround(line []rune, at int) (int, int, bool) {
	for _, unit := range cellUnits {
		if start, size, ok := unitAround(line, []rune(unit), at); ok {
			return start, size, ok
		}
	}
	return 0, 0, false
}

func (m *model) changesUnit(stroke string) bool {
	line, at := m.inputLine()
	inUnit := func(at int) bool {
		if at < 0 || at >= len(line) {
			return false
		}
		_, chip := m.chipAt(line, at)
		_, _, cell := cellUnitAround(line, at)
		return chip || cell
	}
	if stroke == "ctrl+t" {
		at = min(at, len(line)-1)
		return inUnit(at) || inUnit(at-1)
	}
	for at < len(line) && unicode.IsSpace(line[at]) {
		at++
	}
	for ; at < len(line) && !unicode.IsSpace(line[at]); at++ {
		if _, chip := m.chipAt(line, at); chip {
			return true
		}
	}
	return false
}

func letterAround(line string, at int) (int, int, bool) {
	if !strings.ContainsFunc(line, func(r rune) bool { return r > unicode.MaxASCII }) {
		return at, 1, false
	}
	start := 0
	for line != "" {
		letter, _ := ansi.FirstGraphemeCluster(line, ansi.GraphemeWidth)
		size := utf8.RuneCountInString(letter)
		if at < start+size {
			return start, size, size > 1
		}
		start += size
		line = line[len(letter):]
	}
	return 0, 0, false
}

func (m *model) inputView() string {
	view := m.withPlaceholderCommands(shownForm.Replace(m.input.View()))
	word := m.knownCommand()
	if word == "" {
		return view
	}
	view = m.withArgumentHint(view)
	return strings.Replace(view, word, m.th.accentRegular.Render(word), 1)
}

func (m *model) withPlaceholderCommands(view string) string {
	if m.input.Value() != "" || m.placeholder == "" {
		return view
	}
	const underCursor = 1
	plain := m.th.muted.Render(m.th.proseText(m.placeholder)[underCursor:])
	return strings.Replace(view, plain, m.th.shown(m.placeholder[underCursor:], m.th.muted), 1)
}

func (m *model) argumentHint() string {
	value := m.input.Value()
	for _, c := range append(m.slashItems(), m.agentItems()...) {
		if value != c.name()+" " {
			continue
		}
		hint, ok := strings.CutPrefix(m.commandKey(c), value)
		if !ok {
			return ""
		}
		return hint
	}
	return ""
}

func (m *model) withArgumentHint(view string) string {
	hint := m.argumentHint()
	typed := m.input.Value()
	at := strings.Index(view, typed)
	if hint == "" || at < 0 {
		return view
	}
	at += len(typed)
	rest := view[at:]
	room := len(rest) - len(strings.TrimLeft(rest, " "))
	if room < 2 {
		return view
	}
	hint = fit(hint, room-1)
	return view[:at] + m.th.muted.Render(hint) + rest[cellWidth(hint):]
}

func (m *model) knownCommand() string {
	value := m.input.Value()
	if !strings.HasPrefix(value, "/") {
		return ""
	}
	word := strings.Fields(value)[0]
	for _, c := range m.slashItems() {
		if c.name() == word {
			return word
		}
	}
	return ""
}
