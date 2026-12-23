package tui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxFileRows     = 8
	minFileListRows = 2
)

type fileListState int

const (
	filesNotListed fileListState = iota
	filesListing
	filesListed
)

type filesMsg struct {
	files []string
	err   error
}

type fileCompletion struct {
	state  fileListState
	files  []string
	token  string
	sel    int
	top    int
	closed string
}

func (m *model) atToken() (string, bool) {
	if m.cfg.ProjectFiles == nil || m.approval != nil || m.quitting || m.opening != nil || m.picking {
		return "", false
	}
	value := m.input.Value()
	lines := strings.Split(value, "\n")
	last := lines[len(lines)-1]
	if m.input.Line() != len(lines)-1 || m.input.Column() != utf8.RuneCountInString(last) {
		return "", false
	}
	start := strings.LastIndexFunc(value, unicode.IsSpace) + 1
	word := value[start:]
	if !strings.HasPrefix(word, "@") {
		return "", false
	}
	return word, true
}

func (m *model) fileListOpen() bool {
	_, ok := m.atToken()
	return ok && m.at.state == filesListed && m.input.Value() != m.at.closed
}

func (m *model) fileItems() []string {
	if !m.fileListOpen() {
		return nil
	}
	token, _ := m.atToken()
	typed := strings.ToLower(agentdomain.MentionTyped(token))
	var first, rest []string
	for _, f := range m.at.files {
		lower := strings.ToLower(f)
		switch {
		case strings.HasPrefix(lower, typed):
			first = append(first, f)
		case strings.Contains(lower, typed):
			rest = append(rest, f)
		}
	}
	items := append(first, rest...)
	if len(items) == 1 && agentdomain.Mention(items[0]) == token {
		return nil
	}
	if token != m.at.token {
		m.at.token, m.at.sel, m.at.top = token, 0, 0
	}
	return items
}

func (m *model) listFiles() tea.Cmd {
	if _, ok := m.atToken(); !ok {
		if m.at.state == filesListed {
			m.at.state = filesNotListed
		}
		return nil
	}
	if m.at.state != filesNotListed {
		return nil
	}
	m.at.state = filesListing
	list, ctx := m.cfg.ProjectFiles, m.parent
	return func() tea.Msg {
		files, err := list(ctx)
		return filesMsg{files: files, err: err}
	}
}

func (m *model) onFiles(msg filesMsg) {
	if msg.err != nil {
		m.at.state = filesListed
		m.at.files = nil
		m.commitError("couldn't list the project's files for @: " + m.sanitize(msg.err.Error()))
		return
	}
	m.at.state, m.at.files = filesListed, msg.files
}

func (m *model) fileKey(stroke string, items []string) bool {
	m.at.sel = min(m.at.sel, len(items)-1)
	switch stroke {
	case "up":
		m.at.sel = (m.at.sel + len(items) - 1) % len(items)
	case "down":
		m.at.sel = (m.at.sel + 1) % len(items)
	case "tab":
		token, _ := m.atToken()
		m.setInput(strings.TrimSuffix(m.typedText(), token) + agentdomain.Mention(items[m.at.sel]) + " ")
	case "esc":
		m.at.closed = m.input.Value()
	default:
		return false
	}
	return true
}

func (m *model) fileLines(items []string, room int) []string {
	rows := min(len(items), maxFileRows, max(room, 1))
	m.at.top = min(m.at.top, m.at.sel)
	if m.at.sel >= m.at.top+rows {
		m.at.top = m.at.sel - rows + 1
	}
	th := m.th
	lines := make([]string, 0, rows+1)
	for i := m.at.top; i < m.at.top+rows; i++ {
		lead, style := span{"  ", th.plain}, th.muted
		if i == m.at.sel {
			lead, style = span{glyphSelected + " ", th.accentRegular}, th.accentRegular
		}
		lines = append(lines, fit(spans(lead, span{m.reveal(items[i]), style}), m.width))
	}
	var parts []string
	if more := len(items) - rows; more > 0 {
		parts = append(parts, plural(more, "more file", "more files"))
	}
	if m.filesCut() {
		parts = append(parts, m.cutListText())
	}
	if len(parts) == 0 {
		return lines
	}
	parts[0] = "  " + parts[0]
	return append(lines, th.muted.Render(droppingParts(append(parts, "Tab completes", "Esc closes"), m.width)))
}

func (m *model) filesCut() bool {
	return m.cfg.MaxProjectFiles > 0 && len(m.at.files) >= m.cfg.MaxProjectFiles
}

func (m *model) cutListText() string {
	return "first " + conversation.GroupDigits(int64(m.cfg.MaxProjectFiles)) + " files only"
}

func (m *model) noFileLines() []string {
	if !m.fileListOpen() || !m.filesCut() {
		return nil
	}
	token, _ := m.atToken()
	if slices.ContainsFunc(m.at.files, func(f string) bool { return agentdomain.Mention(f) == token }) {
		return nil
	}
	return []string{m.th.muted.Render(droppingParts([]string{"  no match", m.cutListText()}, m.width))}
}
