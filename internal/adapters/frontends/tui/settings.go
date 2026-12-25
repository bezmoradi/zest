package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const runCostKey = "agent.max_run_cost_usd"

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
	Verbosity       string
	Display         Display
	Model           string
	MaxOutputTokens int
	Limits          agentdomain.Limits
	NextRequest     []string
	NextSession     []string
	Restart         []string
	OnSwitch        []string
	Provider        string
}

func (m *model) themeCommand(args []string) {
	if m.cfg.Themes == nil {
		m.commitUsage("themes aren't available in this session")
		return
	}
	switch len(args) {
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
		if err := m.refreshThemeNames(); err != nil {
			m.commitFailure(err, "")
		}
		m.commitUsage(m.settingUsage(settingTheme, ", with at most one theme name"))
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

func (m *model) askColors() tea.Cmd {
	m.askedColors = true
	return tea.RequestBackgroundColor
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
	m.reload(keyUse{})
}

func (m *model) reload(used keyUse) {
	r, err := m.cfg.Reload()
	if err != nil {
		m.commitFailure(err, "nothing changed")
		return
	}
	var rows [][]span
	var now []string
	if used.when == KeyNow {
		now = append(now, used.key)
	}
	_, themeKept := m.sessionOnly[settingTheme]
	_, notifyKept := m.sessionOnly[settingNotify]
	_, modelKept := m.sessionOnly[settingModel]
	_, verbosityKept := m.sessionOnly[settingVerbosity]
	_, limitKept := m.sessionOnly[settingLimit]
	if r.Theme != m.theme && !themeKept {
		now = append(now, "theme "+m.reveal(r.Theme.Name()))
		m.setTheme(r.Theme)
	}
	if m.cfg.Notifier != nil && r.Notify != m.cfg.Notify.setting && !notifyKept {
		now = append(now, "notifications "+r.Notify)
		m.setNotify(m.cfg.Notifier(r.Notify))
	}
	if r.Verbosity != "" && r.Verbosity != m.cfg.Verbosity && !verbosityKept {
		now = append(now, "verbosity "+r.Verbosity)
		m.cfg.Verbosity = r.Verbosity
	}
	if r.Provider == m.cfg.Provider {
		m.providerNext = ""
	} else if r.Provider != "" {
		m.providerNext = r.Provider
	}
	if changed := r.Display.changedFrom(m.cfg.Display); len(changed) > 0 {
		now = append(now, changed...)
		m.cfg.Display = r.Display
		m.restyle()
		m.refreshPlaceholder()
	}
	if r.Scope != "" && r.Scope != m.cfg.Scope {
		now = append(now, "settings scope "+r.Scope)
		m.cfg.Scope = r.Scope
	}
	if len(now) > 0 {
		rows = append(rows, m.reloadRow("applied now: ", now))
	}
	var kept []string
	if themeKept && r.Theme.Name() != m.theme.Name() {
		kept = append(kept, "theme "+m.reveal(m.theme.Name())+" (the file says "+m.reveal(r.Theme.Name())+")")
	}
	if notifyKept && m.cfg.Notifier != nil && r.Notify != m.cfg.Notify.setting {
		kept = append(kept, "notifications "+m.cfg.Notify.setting+" (the file says "+r.Notify+")")
	}
	if verbosityKept && r.Verbosity != "" && r.Verbosity != m.cfg.Verbosity {
		kept = append(kept, "verbosity "+m.cfg.Verbosity+" (the file says "+r.Verbosity+")")
	}
	if modelKept && r.Model != "" && r.Model != m.session.Info.Model {
		kept = append(kept, "model "+m.reveal(m.session.Info.Model)+" (the file says "+m.reveal(r.Model)+")")
	}
	if limitKept {
		r.NextRequest = slices.DeleteFunc(r.NextRequest, func(key string) bool { return key == runCostKey })
		if r.Limits.MaxRunCostMicroUSD != m.cfg.MaxRunCostMicroUSD {
			kept = append(kept, limitChosen(m.cfg.MaxRunCostMicroUSD)+" (the file says "+dollarsPerRun(r.Limits.MaxRunCostMicroUSD)+")")
		}
	} else if r.Limits.MaxRunCostMicroUSD != m.cfg.MaxRunCostMicroUSD && !slices.Contains(r.NextRequest, runCostKey) {
		r.NextRequest = append(r.NextRequest, runCostKey)
	}
	if len(kept) > 0 {
		rows = append(rows, m.reloadRow("kept for this session only: ", kept))
	}
	if m.session.Limits != nil {
		m.session.Limits.SetLimits(r.MaxOutputTokens, r.Limits)
	}
	m.cfg.MaxRunCostMicroUSD = r.Limits.MaxRunCostMicroUSD
	m.keepSessionLimit()
	if r.Model != "" && !modelKept {
		m.next = r.Model
		if r.Model == m.session.Info.Model {
			m.next = ""
		}
	}
	if used.when == KeyNextPrompt {
		rows = append(rows, m.reloadRow("applies"+fromNextPrompt+": ", []string{used.key}))
	}
	if used.when == KeyNextRequest {
		r.NextRequest = append([]string{used.key}, r.NextRequest...)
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
	if len(r.OnSwitch) > 0 {
		rows = append(rows, m.reloadRow("applies when you switch to that provider: ", r.OnSwitch))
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
		where = "in " + shortPath(m.revealLine(fe.Path), m.home)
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

func (m *model) keepSessionOnly() {
	if id, ok := m.sessionOnly[settingModel]; ok && m.session.Model != nil && id != m.session.Info.Model {
		if err := m.session.Model.SetModel(m.parent, id); err != nil {
			m.commitWarning("couldn't keep model " + m.reveal(id) + " for this session: " + m.sanitize(err.Error()))
		} else {
			m.session.Info.Model = id
		}
	}
	if id, ok := m.sessionOnly[settingEffort]; ok && m.cfg.Effort != nil && id != m.cfg.Effort.Effort() {
		if err := m.cfg.Effort.SetEffort(id); err != nil {
			m.commitWarning("couldn't keep effort " + m.reveal(effortLabel(id)) + " for this session: " + m.sanitize(err.Error()))
		}
	}
	m.keepSessionLimit()
}

func (m *model) keepSessionLimit() {
	text, ok := m.sessionOnly[settingLimit]
	if !ok || m.session.Limits == nil {
		return
	}
	micro, err := m.cfg.Settings.ParseLimit(text)
	if err != nil {
		m.commitWarning("couldn't keep spending limit " + m.reveal(text) + " for this session: " + m.sanitize(err.Error()))
		return
	}
	m.session.Limits.SetRunCostLimit(micro)
	m.cfg.MaxRunCostMicroUSD = micro
}
