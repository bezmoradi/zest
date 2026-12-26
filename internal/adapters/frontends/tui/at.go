package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	cut   bool
	err   error
}

type fileCompletion struct {
	state  fileListState
	paths  []projectPath
	shown  []string
	typed  string
	cut    bool
	token  string
	sel    int
	top    int
	closed string
	picked bool
	whole  bool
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
	return agentdomain.TypedMention(last)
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
	if token != m.at.typed {
		m.at.typed, m.at.shown = token, pathsFor(m.at.paths, token)
	}
	if token != m.at.token {
		m.at.token, m.at.sel, m.at.top, m.at.picked = token, 0, 0, false
		m.at.whole = m.namesFile(agentdomain.MentionTyped(token))
	}
	return m.at.shown
}

func (m *model) listFiles() tea.Cmd {
	if _, ok := m.atToken(); !ok {
		m.at.token = ""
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
		files, cut, err := list(ctx)
		return filesMsg{files: files, cut: cut, err: err}
	}
}

func (m *model) onFiles(msg filesMsg) {
	if msg.err != nil {
		m.at.state = filesListed
		m.setPaths(nil, false)
		m.commitError("couldn't list the project's files for @: " + m.sanitize(msg.err.Error()))
		return
	}
	m.at.state = filesListed
	m.setPaths(withFolders(msg.files), msg.cut)
}

func (m *model) setPaths(paths []projectPath, cut bool) {
	m.at.paths, m.at.cut, m.at.shown, m.at.typed = paths, cut, nil, ""
}

func (m *model) fileKey(stroke string, items []string) bool {
	m.at.sel = min(m.at.sel, len(items)-1)
	switch stroke {
	case "up":
		m.at.sel, m.at.picked = (m.at.sel+len(items)-1)%len(items), true
	case "down":
		m.at.sel, m.at.picked = (m.at.sel+1)%len(items), true
	case "tab", "enter":
		if stroke == "enter" && !m.enterCompletes(items[m.at.sel]) {
			return false
		}
		token, _ := m.atToken()
		m.setInput(strings.TrimSuffix(m.typedText(), token) + completedMention(items[m.at.sel]))
	case "esc":
		m.at.closed = m.input.Value()
	default:
		return false
	}
	return true
}

func (m *model) enterCompletes(path string) bool {
	typed := foldCase(agentdomain.MentionTyped(m.at.token))
	return m.at.picked || !m.at.whole && strings.Contains(foldCase(path), typed)
}

func (m *model) namesFile(path string) bool {
	if !filepath.IsAbs(path) {
		path = filepath.Join(m.cfg.Root, path)
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (m *model) fileLines(items []string, room int) []string {
	rows := min(len(items), maxFileRows, max(room, 1))
	under := 0
	if rows < len(items) || m.at.cut {
		under = 1
		rows = min(rows, max(room-under, 1))
	}
	m.at.top = min(m.at.top, m.at.sel)
	if m.at.sel >= m.at.top+rows {
		m.at.top = m.at.sel - rows + 1
	}
	th := m.th
	lines := make([]string, 0, rows+2)
	if rows == min(len(items), maxFileRows) && room > rows+under {
		lines = append(lines, "")
	}
	for i := m.at.top; i < m.at.top+rows; i++ {
		lead, style := span{"  ", th.plain}, th.muted
		if i == m.at.sel {
			lead, style = span{glyphSelected + " ", th.accentRegular}, th.accentRegular
		}
		lines = append(lines, fit(spans(lead, span{m.reveal(items[i]), style}), m.width))
	}
	parts := hiddenRows{above: m.at.top, below: len(items) - rows - m.at.top}.marks()
	if m.at.cut {
		parts = append(parts, m.cutListText())
	}
	if len(parts) == 0 {
		return lines
	}
	parts[0] = sideMargin + parts[0]
	completes := "Tab completes"
	if m.enterCompletes(items[m.at.sel]) {
		completes = "Tab or Enter completes"
	}
	return append(lines, th.muted.Render(droppingParts(append(parts, completes, "Esc closes"), m.width)))
}

func (m *model) cutListText() string {
	return "first " + conversation.GroupDigits(int64(m.cfg.MaxProjectFiles)) + " files only"
}

func (m *model) noFileLines(room int) []string {
	if !m.fileListOpen() || !m.at.cut {
		return nil
	}
	token, _ := m.atToken()
	if slices.ContainsFunc(m.at.paths, func(p projectPath) bool { return agentdomain.Mention(p.path) == token }) {
		return nil
	}
	line := m.th.muted.Render(droppingParts([]string{"  no match", m.cutListText()}, m.width))
	if room < 2 {
		return []string{line}
	}
	return []string{"", line}
}
