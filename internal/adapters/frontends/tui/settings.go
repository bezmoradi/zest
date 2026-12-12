package tui

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

type ThemeInfo struct {
	Name       string
	Appearance string
	BuiltIn    bool
	Problem    string
}

type Themes interface {
	Folder() string
	Load(name string) (Theme, error)
	List() ([]ThemeInfo, error)
}

type Reloaded struct {
	Theme           Theme
	Model           string
	MaxOutputTokens int
	Limits          agentdomain.Limits
	NextRequest     []string
	NextSession     []string
	Restart         []string
}

func (m *model) themeCommand(args []string) {
	if m.cfg.Themes == nil {
		m.commitInfo([]span{{"themes aren't available in this session", m.th.danger}})
		return
	}
	switch len(args) {
	case 0:
		m.listThemes()
	case 1:
		t, err := m.cfg.Themes.Load(args[0])
		if err != nil {
			m.commitFailure(err, "the theme stays "+m.reveal(m.theme.Name()))
			return
		}
		m.setTheme(t)
		m.commitInfo([]span{{"theme " + m.reveal(t.Name()) + " for this session; set ui.theme in config.toml to keep it", m.th.muted}})
	default:
		m.commitInfo([]span{{"usage: /theme [<name>], with at most one theme name", m.th.danger}})
	}
}

func (m *model) listThemes() {
	themes, err := m.cfg.Themes.List()
	if err != nil {
		m.commitFailure(err, "")
		return
	}
	folder := shortPath(m.reveal(m.cfg.Themes.Folder()), m.home)
	width := 0
	for _, t := range themes {
		width = max(width, ansi.StringWidth(m.reveal(t.Name)))
	}
	rows := [][]span{{{"themes", m.th.strong}, {" · files go in ", m.th.muted}, {folder, m.th.plain}}}
	for _, t := range themes {
		name := m.reveal(t.Name)
		about, style := m.themeAbout(t)
		row := []span{{name + strings.Repeat(" ", width-ansi.StringWidth(name)+2), m.th.accent}, {about, style}}
		if t.Name == m.theme.Name() {
			row = append(row, span{separator, m.th.rule}, span{"current", m.th.strong})
		}
		rows = append(rows, row)
	}
	m.commitInfo(rows...)
}

func (m *model) themeAbout(t ThemeInfo) (string, lipgloss.Style) {
	switch {
	case t.Problem != "":
		return "can't be used: " + m.sanitize(t.Problem), m.th.danger
	case t.BuiltIn:
		return "built-in, dark and light", m.th.muted
	}
	return m.sanitize(t.Appearance), m.th.muted
}

func (m *model) setTheme(t Theme) {
	m.theme = t
	m.restyle()
}

func (m *model) reloadCommand(args []string) {
	if len(args) != 0 {
		m.commitInfo([]span{{"usage: /reload, with no arguments", m.th.danger}})
		return
	}
	if m.cfg.Reload == nil {
		m.commitInfo([]span{{"/reload isn't available in this session", m.th.danger}})
		return
	}
	r, err := m.cfg.Reload()
	if err != nil {
		m.commitFailure(err, "nothing changed")
		return
	}
	var rows [][]span
	if r.Theme != m.theme {
		rows = append(rows, m.reloadRow("applied now: ", []string{"theme " + m.reveal(r.Theme.Name())}))
		m.setTheme(r.Theme)
	}
	if m.session.Limits != nil {
		m.session.Limits.SetLimits(r.MaxOutputTokens, r.Limits)
	}
	m.cfg.MaxRunCostMicroUSD = r.Limits.MaxRunCostMicroUSD
	if r.Model != "" && !m.chosen {
		m.next = r.Model
		if r.Model == m.session.Info.Model {
			m.next = ""
		}
	}
	if len(r.NextRequest) > 0 {
		rows = append(rows, m.reloadRow("applies from the next request: ", r.NextRequest))
	}
	if len(r.NextSession) > 0 {
		rows = append(rows, m.reloadRow("waits for /new: ", r.NextSession))
	}
	if len(r.Restart) > 0 {
		rows = append(rows, m.reloadRow("waits for a restart of Zest: ", r.Restart))
	}
	if len(rows) == 0 {
		m.commitInfo([]span{{"config reloaded: nothing changed", m.th.muted}})
		return
	}
	m.commitInfo(append([][]span{{{"config reloaded", m.th.strong}}}, rows...)...)
}

func (m *model) reloadRow(label string, keys []string) []span {
	return []span{{label, m.th.muted}, {strings.Join(keys, ", "), m.th.plain}}
}

func (m *model) commitFailure(err error, outcome string) {
	text := m.sanitize(err.Error())
	var where string
	if fe, ok := errors.AsType[*FileError](err); ok {
		text = m.sanitize(fmt.Sprintf("%s: %s", fe.What, fe.Problem))
		where = "in " + shortPath(m.reveal(fe.Path), m.home)
	}
	lead := span{glyphError + " ", m.th.danger.Bold(true)}
	m.commitWrapped(lead, text, m.th.danger)
	if where != "" {
		m.commitWrapped(span{"  ", m.th.plain}, where, m.th.muted)
	}
	if outcome != "" {
		m.commitWrapped(span{"  ", m.th.plain}, outcome, m.th.muted)
	}
}
