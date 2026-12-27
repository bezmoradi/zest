package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxFileRows     = 8
	minFileListRows = 2
	foundRedraw     = 100 * time.Millisecond
	foundWaiting    = 256
)

type fileListState int

const (
	filesNotListed fileListState = iota
	filesListing
	filesListed
)

type filesMsg struct {
	files []string
	rest  tea.Cmd
	cut   bool
	err   error
}

type fileReading struct {
	found chan string
	cut   bool
	err   error
}

type fileCompletion struct {
	state  fileListState
	paths  []projectPath
	listed map[string]bool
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
	return ok && m.at.state != filesNotListed && m.input.Value() != m.at.closed
}

func (m *model) fileItems() []string {
	if !m.fileListOpen() {
		return nil
	}
	token, _ := m.atToken()
	before := m.at.shown
	if token != m.at.typed {
		m.at.typed, m.at.shown = token, pathsFor(m.at.paths, token)
	}
	if token != m.at.token {
		m.at.token, m.at.picked = token, false
		m.at.whole = m.namesFile(agentdomain.MentionTyped(token))
	}
	m.selectFile(before)
	return m.at.shown
}

func (m *model) selectFile(before []string) {
	if m.at.picked && m.at.sel < len(before) {
		if now := slices.Index(m.at.shown, before[m.at.sel]); now >= 0 {
			m.at.top += now - m.at.sel
			m.at.sel = now
			return
		}
	}
	m.at.sel, m.at.top, m.at.picked = 0, 0, false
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
	m.forgetPaths()
	reading := &fileReading{found: make(chan string, foundWaiting)}
	list, ctx := m.cfg.ProjectFiles, m.parent
	return tea.Batch(func() tea.Msg {
		reading.read(ctx, list)
		return nil
	}, reading.next)
}

func (r *fileReading) read(ctx context.Context, list func(context.Context, func(string)) (bool, error)) {
	defer close(r.found)
	r.cut, r.err = list(ctx, func(path string) {
		select {
		case r.found <- path:
		case <-ctx.Done():
		}
	})
}

func (r *fileReading) next() tea.Msg {
	redraw := time.NewTicker(foundRedraw)
	defer redraw.Stop()
	var files []string
	for {
		select {
		case path, open := <-r.found:
			if !open {
				return filesMsg{files: files, cut: r.cut, err: r.err}
			}
			files = append(files, path)
		case <-redraw.C:
			if len(files) > 0 {
				return filesMsg{files: files, rest: r.next}
			}
		}
	}
}

func (m *model) onFiles(msg filesMsg) tea.Cmd {
	if msg.err != nil {
		m.at.state = filesListed
		m.forgetPaths()
		m.commitError("couldn't list the project's files for @: " + m.sanitize(msg.err.Error()))
		return nil
	}
	m.at.paths = append(m.at.paths, withFolders(msg.files, m.at.listed)...)
	m.at.typed = ""
	if msg.rest == nil {
		m.at.state, m.at.cut = filesListed, msg.cut
	}
	return msg.rest
}

func (m *model) forgetPaths() {
	m.at.paths, m.at.listed, m.at.cut, m.at.shown, m.at.typed = nil, map[string]bool{}, false, nil, ""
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
	m.at.top = max(min(m.at.top, m.at.sel, len(items)-rows), 0)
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
