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
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	maxFileRows     = 8
	minFileListRows = 2
	foundRedraw     = 100 * time.Millisecond
	foundWaiting    = 256
)

type filesMsg struct {
	reading *fileReading
	files   []string
	ended   bool
}

type fileReading struct {
	stop  context.CancelFunc
	found chan string
	cut   bool
	err   error
}

type fileCompletion struct {
	reading *fileReading
	paths   []projectPath
	listed  map[string]bool
	shown   []string
	typed   string
	cut     bool
	token   string
	sel     int
	top     int
	closed  string
	picked  bool
	whole   bool
}

func (m *model) lineBeforeCursor() (string, bool) {
	if m.approval != nil || m.quitting || m.opening != nil || m.picking || m.typesOwnCommand() {
		return "", false
	}
	value := m.input.Value()
	lines := strings.Split(value, "\n")
	last := lines[len(lines)-1]
	if m.input.Line() != len(lines)-1 || m.input.Column() != utf8.RuneCountInString(last) {
		return "", false
	}
	return last, true
}

func (m *model) atToken() (string, bool) {
	if m.cfg.ProjectFiles == nil {
		return "", false
	}
	line, typing := m.lineBeforeCursor()
	if !typing {
		return "", false
	}
	return agentdomain.TypedMention(line)
}

func (m *model) fileListOpen() bool {
	_, ok := m.atToken()
	return ok && m.at.reading != nil && m.input.Value() != m.at.closed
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
	if _, ok := m.atToken(); !ok || m.input.Value() == m.at.closed {
		m.leaveFiles()
		return nil
	}
	if m.at.reading != nil {
		return nil
	}
	m.forgetPaths()
	ctx, stop := context.WithCancel(m.parent)
	reading := &fileReading{stop: stop, found: make(chan string, foundWaiting)}
	m.at.reading = reading
	list := m.cfg.ProjectFiles
	return tea.Batch(func() tea.Msg {
		reading.read(ctx, list)
		return nil
	}, reading.next)
}

func (m *model) leaveFiles() {
	m.at.token = ""
	if m.at.reading != nil {
		m.at.reading.stop()
		m.at.reading = nil
	}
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
				return filesMsg{reading: r, files: files, ended: true}
			}
			files = append(files, path)
		case <-redraw.C:
			if len(files) > 0 {
				return filesMsg{reading: r, files: files}
			}
		}
	}
}

func (m *model) onFiles(msg filesMsg) tea.Cmd {
	if msg.reading != m.at.reading {
		return nil
	}
	if msg.ended {
		msg.reading.stop()
		if err := msg.reading.err; err != nil {
			m.forgetPaths()
			m.commitError("couldn't list the project's files for @: " + m.errorText(err))
			return nil
		}
	}
	m.at.paths = append(m.at.paths, withFolders(msg.files, m.at.listed)...)
	m.at.typed = ""
	if msg.ended {
		m.at.cut = msg.reading.cut
		return nil
	}
	return msg.reading.next
}

func (m *model) forgetPaths() {
	m.at.paths, m.at.listed, m.at.cut, m.at.shown, m.at.typed = nil, map[string]bool{}, false, nil, ""
}

func (m *model) fileKey(stroke string, items []string) bool {
	m.at.sel = min(m.at.sel, len(items)-1)
	if pick, ok := moved(stroke, m.at.sel, len(items)); ok {
		m.at.sel, m.at.picked = pick, true
		return true
	}
	switch stroke {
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
	l := &list{pick: m.at.sel, top: m.at.top, keys: completionKeys(m.enterCompletes(items[m.at.sel]))}
	for _, path := range items {
		l.rows = append(l.rows, screen.Record{Name: m.reveal(path)})
	}
	if m.at.cut {
		l.marks = []string{m.cutListText()}
	}
	lines := m.completionLines(l, room)
	m.at.top = l.top
	return lines
}

func completionKeys(enterCompletes bool) []string {
	if enterCompletes {
		return []string{"Tab or " + keysChoose, keysClose}
	}
	return []string{"Tab to complete", keysClose}
}

func (m *model) completionLines(l *list, room int) []string {
	l.th, l.width, l.cut = m.th.inList(), m.width, true
	most := maxFileRows + 1
	var lines []string
	if room > min(len(l.rows)+len(l.marks), most) {
		lines = append(lines, "")
		room--
	}
	return append(lines, l.lines(min(room, most))...)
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
