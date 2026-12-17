package tui

import (
	"errors"
	"fmt"
	"strings"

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
	Notify          string
	Scope           string
	Model           string
	MaxOutputTokens int
	Limits          agentdomain.Limits
	NextRequest     []string
	NextSession     []string
	Restart         []string
}

func (m *model) themeCommand(args []string) {
	if m.cfg.Themes == nil {
		m.commitUsage("themes aren't available in this session")
		return
	}
	switch len(args) {
	case 0:
		m.openPicker(settingTheme)
	case 1:
		choices, err := m.themeChoices()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		if !m.listed(choices, args[0], "theme") {
			return
		}
		if err := m.chooseSetting(settingTheme, args[0]); err != nil {
			m.commitFailure(err, "the theme stays "+m.reveal(m.theme.Name()))
		}
	default:
		m.commitUsage("usage: /theme [<name>], with at most one theme name")
	}
}

func (m *model) themeAbout(t ThemeInfo) string {
	switch {
	case t.Problem != "":
		return "can't be used: " + m.sanitize(t.Problem)
	case t.BuiltIn:
		return "built-in, dark and light"
	}
	return m.sanitize(t.Appearance)
}

func (m *model) setTheme(t Theme) {
	m.theme = t
	m.restyle()
}

func (m *model) reloadCommand(args []string) {
	if len(args) != 0 {
		m.commitUsage("usage: /reload, with no arguments")
		return
	}
	if m.cfg.Reload == nil {
		m.commitUsage("/reload isn't available in this session")
		return
	}
	r, err := m.cfg.Reload()
	if err != nil {
		m.commitFailure(err, "nothing changed")
		return
	}
	var rows [][]span
	var now []string
	if r.Theme != m.theme {
		now = append(now, "theme "+m.reveal(r.Theme.Name()))
		m.setTheme(r.Theme)
	}
	if m.cfg.Notifier != nil && r.Notify != m.cfg.Notify.setting {
		now = append(now, "notifications "+r.Notify)
		m.setNotify(m.cfg.Notifier(r.Notify))
	}
	if r.Scope != "" && r.Scope != m.cfg.Scope {
		now = append(now, "settings scope "+r.Scope)
		m.cfg.Scope = r.Scope
	}
	m.limitOverride = ""
	if len(now) > 0 {
		rows = append(rows, m.reloadRow("applied now: ", now))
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
	m.commitDone(append([][]span{{{"config reloaded", m.th.strong}}}, rows...)...)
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
