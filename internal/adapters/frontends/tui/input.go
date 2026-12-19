package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	hintReturned  = "the run didn't finish, so the queued prompt is back in the input"
	chipLabelHead = "[pasted text"
)

type queuedPrompt struct {
	shown  string
	text   string
	att    attached
	pastes []pastedText
}

type pastedText struct {
	label  string
	text   string
	image  *conversation.Image
	number int
}

type historyMsg struct {
	prompts []string
	err     error
}

func (m *model) menuItems() []slashCommand {
	if m.approval != nil || m.quitting || m.opening != nil {
		return nil
	}
	typed := m.input.Value()
	if !strings.HasPrefix(typed, "/") || strings.ContainsAny(typed, " \t\n") || typed == m.menuClosed {
		return nil
	}
	var items []slashCommand
	for _, c := range m.slashItems() {
		if c.matches(typed) {
			items = append(items, c)
		}
	}
	if len(items) == 1 && items[0].name() == typed {
		return nil
	}
	if typed != m.menuFor {
		m.menuFor, m.menuSel, m.menuTop = typed, 0, 0
		m.refreshThemeNames()
	}
	return items
}

func (m *model) menuKey(stroke string, items []slashCommand) (tea.Cmd, bool) {
	m.menuSel = min(m.menuSel, len(items)-1)
	switch stroke {
	case "up":
		m.menuSel = max(m.menuSel-1, 0)
	case "down":
		m.menuSel = min(m.menuSel+1, len(items)-1)
	case "tab":
		m.setInput(items[m.menuSel].fill)
	case "esc":
		m.menuClosed = m.input.Value()
	case "enter":
		m.setInput(items[m.menuSel].fill)
		return m.submit(false), true
	default:
		return nil, false
	}
	return nil, true
}

func (m *model) menuLines(items []slashCommand, room int) []string {
	th := m.th
	var lines []string
	if m.run != nil {
		room--
		lines = append(lines, fit(spans(span{"  ", th.plain}, span{"available when the model finishes", th.muted}), m.width))
	}
	room = max(room, 1)
	keyWidth := 0
	for _, c := range m.slashItems() {
		if w := cellWidth(m.commandKey(c)); w <= commandColumnCap {
			keyWidth = max(keyWidth, w)
		}
	}
	blocks := make([][]string, len(items))
	for i, c := range items {
		lead, keyStyle := span{"  ", th.plain}, th.muted
		if i == m.menuSel {
			lead, keyStyle = span{glyphSelected + " ", th.accentRegular}, th.accentRegular
		}
		blocks[i] = m.menuItemLines(lead, m.commandKey(c), keyStyle, c.about, keyWidth)
	}
	m.menuTop = min(m.menuTop, m.menuSel)
	for m.menuTop < m.menuSel && blockHeight(blocks[m.menuTop:m.menuSel+1]) > room {
		m.menuTop++
	}
	used := 0
	for i := m.menuTop; i < len(items); i++ {
		if i > m.menuSel && used+len(blocks[i]) > room {
			break
		}
		lines = append(lines, blocks[i]...)
		used += len(blocks[i])
	}
	return lines
}

func blockHeight(blocks [][]string) int {
	height := 0
	for _, b := range blocks {
		height += len(b)
	}
	return height
}

func (m *model) menuItemLines(lead span, key string, keyStyle lipgloss.Style, about string, keyWidth int) []string {
	start := cellWidth(lead.text) + keyWidth + reportGap
	if cellWidth(key) <= keyWidth {
		padded := key + strings.Repeat(" ", keyWidth-cellWidth(key)+reportGap)
		return []string{fit(spans(lead, span{padded, keyStyle}, span{fit(about, m.width-start), m.th.muted}), m.width)}
	}
	var out []string
	indent := span{strings.Repeat(" ", cellWidth(lead.text)), m.th.plain}
	for i, line := range wrapChoices(key, m.width-cellWidth(lead.text)) {
		first := indent
		if i == 0 {
			first = lead
		}
		out = append(out, spans(first, span{line, keyStyle}))
	}
	return append(out, fit(spans(span{strings.Repeat(" ", start), m.th.plain}, span{fit(about, m.width-start), m.th.muted}), m.width))
}

func (m *model) setInput(text string) {
	m.input.SetValue(text)
	m.input.MoveToEnd()
}

func (m *model) loadHistory() tea.Cmd {
	sessions, root, limit := m.sessions, m.cfg.Root, m.cfg.PromptHistory
	if limit == 0 {
		return nil
	}
	return func() tea.Msg {
		prompts, err := sessions.Prompts(root, limit)
		return historyMsg{prompts: prompts, err: err}
	}
}

func (m *model) onHistory(msg historyMsg) {
	if msg.err != nil {
		m.commitError("couldn't read the prompt history: " + m.sanitize(msg.err.Error()))
		return
	}
	loaded := msg.prompts
	if n := len(loaded); n > 0 && len(m.history) > 0 && loaded[n-1] == m.history[0] {
		loaded = loaded[:n-1]
	}
	m.history = append(append([]string{}, loaded...), m.history...)
	if extra := len(m.history) - m.cfg.PromptHistory; extra > 0 {
		m.history = slices.Delete(m.history, 0, extra)
	}
}

func (m *model) remember(text string) {
	m.histPos = 0
	m.draft = ""
	if m.cfg.PromptHistory == 0 || strings.TrimSpace(text) == "" || (len(m.history) > 0 && m.history[len(m.history)-1] == text) {
		return
	}
	m.history = append(m.history, text)
	if extra := len(m.history) - m.cfg.PromptHistory; extra > 0 {
		m.history = slices.Delete(m.history, 0, extra)
	}
}

func (m *model) recall(older bool) bool {
	pos := m.histPos - 1
	if older {
		pos = m.histPos + 1
	}
	if pos < 0 || pos > len(m.history) {
		return false
	}
	if m.histPos == 0 {
		m.draft = m.input.Value()
	}
	m.histPos = pos
	if pos == 0 {
		m.setInput(m.draft)
		return true
	}
	m.input.SetValue(m.history[len(m.history)-pos])
	m.menuClosed = m.input.Value()
	if older && m.input.LineCount() > 1 {
		m.input.MoveToBegin()
	}
	return true
}

func (m *model) onFirstRow() bool {
	return m.input.Line() == 0 && m.input.LineInfo().RowOffset == 0
}

func (m *model) onLastRow() bool {
	info := m.input.LineInfo()
	return m.input.Line() == m.input.LineCount()-1 && info.RowOffset == info.Height-1
}

func (m *model) queuePrompt(shown, text string, att attached) {
	var pastes []pastedText
	for _, p := range m.pastes {
		if p.image == nil && strings.Contains(shown, p.label) {
			pastes = append(pastes, p)
		}
	}
	m.queued = append(m.queued, queuedPrompt{shown: shown, text: text, att: att, pastes: pastes})
	m.input.Reset()
	m.pastes = nil
	m.clearHint()
}

func (m *model) takeBack() {
	last := m.queued[len(m.queued)-1]
	m.queued = m.queued[:len(m.queued)-1]
	m.setInput(m.restoreQueued(last, ""))
	m.pastes = append(m.pastes, last.att.chips...)
}

func (m *model) restoreQueued(q queuedPrompt, around string) string {
	for _, p := range q.pastes {
		if strings.Contains(around, p.label) || m.chipTaken(p.label) {
			return q.text
		}
	}
	m.pastes = append(m.pastes, q.pastes...)
	return q.shown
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
		cmd := m.startRun(next.shown, next.text, next.att)
		if m.run != nil && !since.IsZero() {
			m.run.started = since
		}
		return cmd
	}
	texts := make([]string, 0, len(m.queued)+1)
	for _, q := range m.queued {
		texts = append(texts, m.restoreQueued(q, strings.Join(texts, "\n")))
		m.pastes = append(m.pastes, q.att.chips...)
	}
	if rest := m.input.Value(); rest != "" {
		texts = append(texts, rest)
	}
	m.queued = nil
	m.setInput(strings.Join(texts, "\n"))
	return m.setHint(hintReturned, true)
}

func (m *model) queuedLines() []string {
	lines := make([]string, 0, len(m.queued))
	for _, q := range m.queued {
		first, _, _ := strings.Cut(m.prose(q.shown), "\n")
		lines = append(lines, fit(spans(span{"  queued: ", m.th.muted}, span{first, m.th.plain}), m.width))
	}
	return lines
}

func unixLineEndings(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

func (m *model) paste(text string) bool {
	lines := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
	if lines <= m.cfg.Display.PasteChipLines && utf8.RuneCountInString(text) <= m.cfg.Display.PasteChipChars {
		return false
	}
	shown := m.input.Value() + "\n" + m.draft
	kept := m.pastes[:0]
	for _, p := range m.pastes {
		if strings.Contains(shown, p.label) {
			kept = append(kept, p)
		}
	}
	m.pastes = kept
	count := plural(lines, "line", "lines")
	label := chipLabelHead + ", " + count + "]"
	for n := 2; m.chipTaken(label); n++ {
		label = fmt.Sprintf("%s %d, %s]", chipLabelHead, n, count)
	}
	m.pastes = append(m.pastes, pastedText{label: label, text: text})
	m.input.InsertString(label)
	return true
}

func (m *model) chipTaken(label string) bool {
	if strings.Contains(m.input.Value(), label) {
		return true
	}
	for _, p := range m.pastes {
		if p.label == label {
			return true
		}
	}
	return false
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

func (m *model) deleteChip(backward bool) bool {
	lines := strings.Split(m.input.Value(), "\n")
	row, col := m.input.Line(), m.input.Column()
	if row >= len(lines) {
		return false
	}
	line := []rune(lines[row])
	col = min(col, len(line))
	for i, p := range m.pastes {
		label := []rune(p.label)
		var at int
		switch {
		case backward && col >= len(label) && string(line[col-len(label):col]) == p.label:
			at = col - len(label)
		case !backward && col+len(label) <= len(line) && string(line[col:col+len(label)]) == p.label:
			at = col
		default:
			continue
		}
		key := tea.KeyPressMsg{Code: tea.KeyBackspace}
		if at == col {
			key = tea.KeyPressMsg{Code: tea.KeyDelete}
		}
		for range label {
			m.input, _ = m.input.Update(key)
		}
		m.pastes = append(m.pastes[:i], m.pastes[i+1:]...)
		return true
	}
	return false
}

func (m *model) inputView() string {
	view := m.input.View()
	word := m.knownCommand()
	if word == "" {
		return view
	}
	return strings.Replace(view, word, m.th.accentRegular.Render(word), 1)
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
