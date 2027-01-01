package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const runCostKey = "agent.max_run_cost_usd"

type ThemeInfo struct {
	Name       string
	Appearance string
	BuiltIn    bool
	Problem    string
	Hides      []string
}

type Themes interface {
	Folder() string
	Load(name string) (Theme, error)
	List() ([]ThemeInfo, error)
	Unsaid(theme string, items []string) ([]string, error)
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
	OnReload        []string
	WithNew         []string
	Restart         []string
	OnSwitch        []string
	Provider        string
	PromptHistory   int
	Effort          string
	Notices         []agentdomain.Notice
}

func (r *Reloaded) changes(key string) bool {
	return r != nil && slices.Contains(r.OnReload, key)
}

func (m *model) themeCommand(args []string) {
	if m.cfg.Themes == nil {
		m.commitError("themes aren't available in this session")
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
		m.commitError(m.settingUsage(settingTheme, ", with at most one theme name"))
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
	m.others.due = true
	m.takeLook()
	m.restyle()
}

func (m *model) sayUnplaced() {
	m.sayMissing()
	unplaced := m.theme.layout.Unplaced
	if len(unplaced) == 0 || m.cfg.Themes == nil {
		return
	}
	unsaid, err := m.cfg.Themes.Unsaid(m.theme.Name(), unplaced)
	if err != nil {
		m.commitError("couldn't note what theme " + m.reveal(m.theme.Name()) + " leaves out: " + m.errorText(err))
	}
	switch len(unsaid) {
	case 0:
	case 1:
		m.commitWarning("theme " + m.reveal(m.theme.Name()) + " neither places nor hides " + unsaid[0] + ", so it stands where the default theme has it")
	default:
		m.commitWarning("theme " + m.reveal(m.theme.Name()) + " neither places nor hides " + strings.Join(unsaid, ", ") + ", so they stand where the default theme has them")
	}
}

func (m *model) reloadCommand(args []string) tea.Cmd {
	if len(args) != 0 {
		m.commitError("usage: `/reload`, with no arguments")
		return nil
	}
	m.own.apply = false
	return m.openSession(openReload, "", m.reloadOpen())
}

func (m *model) reloadOpen() func(context.Context) (Session, error) {
	kept, sessions := m.keptChoices(), m.sessions
	return func(ctx context.Context) (Session, error) {
		return sessions.Reload(ctx, kept)
	}
}

func (m *model) keptChoices() KeptChoices {
	model := m.cfg.SessionOnly.keeps(settingModel)
	effort := m.cfg.SessionOnly.keeps(settingEffort)
	return KeptChoices{KeepModel: model, KeepEffort: effort}
}

func (m *model) onReloaded(o *openingSession, s Session) tea.Cmd {
	m.countUse(o.use)
	m.reopened(s)
	rows := m.useReloaded(*s.Reloaded, keyUse{}, forOpenSession)
	if len(rows) == 0 {
		m.commitNote(configReloaded+": nothing changed", asDetail)
	} else {
		m.commitReloaded(rows)
	}
	m.showReopened(s)
	return m.wakeIfDue()
}

func (m *model) reopened(s Session) {
	old := m.session
	s.Resumed, s.ContextTokens, s.Interrupted = old.Resumed, old.ContextTokens, old.Interrupted
	s.History, s.Typed, s.PromptSeqs, s.CopiedSeqs = old.History, old.Typed, old.PromptSeqs, old.CopiedSeqs
	s.FromZest, s.WebCalls, s.Builds, s.Usage = old.FromZest, old.WebCalls, old.Builds, old.Usage
	s.OwnRuns, s.OwnRunsWaiting = old.OwnRuns, old.OwnRunsWaiting
	m.session = s
	m.takeOtherItems()
	m.keepSessionOnly()
}

func (m *model) showReopened(s Session) {
	for _, n := range s.Notices {
		m.commitNotice(n)
	}
	m.showReloadedModes()
	m.sayUnplaced()
	m.wantsModels = m.unlistedModel() != ""
}

func (m *model) showReloadedModes() {
	autopilot, readOnly := m.autopilotOn, m.readOnly
	m.autopilotOn = m.session.Autopilot != nil && m.session.Autopilot.Autopilot()
	m.readOnly = m.session.ReadOnly != nil && m.session.ReadOnly.ReadOnly()
	if m.session.Builder != nil {
		m.builderOn = m.session.Builder.BuilderOn()
	}
	if m.autopilotOn != autopilot {
		m.sayAutopilot()
	}
	if m.readOnly != readOnly {
		m.modeChosen(settingReadOnly, m.readOnly, "", ", as the config file says")
	}
}

func (m *model) reload(used keyUse) {
	r, err := m.cfg.Reload()
	if err != nil {
		m.commitFailure(err, "nothing changed")
		return
	}
	for _, notice := range r.Notices {
		m.commitNotice(notice)
	}
	m.commitRows("settings updated", m.useReloaded(r, used, forSettings))
	m.sayUnplaced()
}

func (m *model) showReloaded(s Session) {
	if s.NotReloaded != nil {
		text, where := m.failureText(s.NotReloaded)
		m.commitWarning("the new session uses the settings Zest read before: " + text)
		if where != "" {
			m.commitNote(where, asDetail)
		}
		return
	}
	if s.Reloaded == nil {
		return
	}
	m.commitReloaded(m.useReloaded(*s.Reloaded, keyUse{}, forNewSession))
	m.sayUnplaced()
}

func (m *model) commitReloaded(rows [][]cell) {
	m.commitRows(configReloaded, rows)
}

func (m *model) commitApplied(rows [][]cell) {
	m.commitRows("change applied", rows)
}

func (m *model) commitRows(title string, rows [][]cell) {
	if len(rows) > 0 {
		m.commitDone(append([][]cell{{{title, asValue}}}, rows...)...)
	}
}

const configReloaded = "config reloaded"

type reloadFor int

const (
	forSettings reloadFor = iota
	forOpenSession
	forNewSession
	forOwnChange
)

func (m *model) useReloaded(r Reloaded, used keyUse, why reloadFor) [][]cell {
	var rows [][]cell
	var now []string
	if used.when == KeyNow {
		now = append(now, m.changedTo(used.key, m.valueInUse(used.key)))
	}
	themeKept := m.cfg.SessionOnly.keeps(settingTheme) || m.cfg.Clean
	notifyKept := m.cfg.SessionOnly.keeps(settingNotify)
	modelKept := m.cfg.SessionOnly.keeps(settingModel)
	verbosityKept := m.cfg.SessionOnly.keeps(settingVerbosity)
	limitKept := m.cfg.SessionOnly.keeps(settingLimit)
	if !r.Theme.same(m.theme) && !themeKept {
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
	if changed := m.displayChanges(r.Display); len(changed) > 0 {
		now = append(now, changed...)
		counted := m.cfg.Display.MostUsed > 0
		m.cfg.Display, m.menuFor = r.Display, ""
		m.others.due = true
		if !counted {
			m.loadUses()
		}
		m.restyle()
		m.refreshPlaceholder()
	}
	if r.Scope != "" && r.Scope != m.cfg.Scope {
		now = append(now, m.changedTo("ui.settings_scope", r.Scope))
		m.cfg.Scope = r.Scope
	}
	if why != forSettings && r.PromptHistory != m.cfg.PromptHistory {
		r.OnReload = slices.DeleteFunc(r.OnReload, func(key string) bool { return key == promptHistoryKey })
		m.usePromptHistory(r.PromptHistory)
		now = append(now, m.changedTo(promptHistoryKey, m.valueInUse(promptHistoryKey)))
	}
	if why != forSettings && r.changes(itemsKey) {
		r.OnReload = slices.DeleteFunc(r.OnReload, func(key string) bool { return key == itemsKey })
		now = append(now, m.settingName(itemsKey))
	}
	if why == forSettings && m.autopilotOn && m.session.Autopilot != nil && !m.session.Autopilot.Autopilot() {
		now = append(now, "autopilot off, as this folder holds your home folder")
		m.autopilotOn = false
	}
	if len(now) > 0 {
		rows = append(rows, m.reloadRow("applied now: ", now))
	}
	var kept []string
	if themeKept && !m.cfg.Clean && r.Theme.Name() != m.theme.Name() {
		kept = append(kept, "theme "+m.reveal(m.theme.Name())+" (the file says "+m.reveal(r.Theme.Name())+")")
	}
	if notifyKept && m.cfg.Notifier != nil && r.Notify != m.cfg.Notify.setting {
		kept = append(kept, "notifications "+m.cfg.Notify.setting+" (the file says "+r.Notify+")")
	}
	if verbosityKept && r.Verbosity != "" && r.Verbosity != m.cfg.Verbosity {
		kept = append(kept, "verbosity "+m.cfg.Verbosity+" (the file says "+r.Verbosity+")")
	}
	if modelKept {
		r.OnReload = slices.DeleteFunc(r.OnReload, func(key string) bool { return key == modelKey })
		if r.Model != "" && r.Model != m.session.Info.Model {
			kept = append(kept, "model "+m.reveal(m.session.Info.Model)+" (the file says "+m.reveal(r.Model)+")")
		}
	}
	if m.cfg.SessionOnly.keeps(settingEffort) && slices.Contains(r.OnReload, m.effortKey()) {
		r.OnReload = slices.DeleteFunc(r.OnReload, func(key string) bool { return key == m.effortKey() })
		kept = append(kept, "effort "+m.reveal(effortLabel(m.cfg.Effort.Effort()))+" (the file says "+m.reveal(effortLabel(r.Effort))+")")
	}
	if limitKept {
		r.NextRequest = slices.DeleteFunc(r.NextRequest, func(key string) bool { return key == runCostKey })
		if r.Limits.MaxRunCostMicroUSD != m.cfg.MaxRunCostMicroUSD {
			kept = append(kept, limitChosen(m.cfg.MaxRunCostMicroUSD)+" (the file says "+dollarsPerRun(r.Limits.MaxRunCostMicroUSD)+")")
		}
	} else if r.Limits.MaxRunCostMicroUSD != m.cfg.MaxRunCostMicroUSD && !slices.Contains(r.NextRequest, runCostKey) {
		r.NextRequest = append(r.NextRequest, runCostKey)
	}
	if len(kept) > 0 && why != forOwnChange {
		rows = append(rows, m.reloadRow("kept for this session only: ", kept))
	}
	if m.session.Limits != nil {
		m.session.Limits.SetLimits(r.MaxOutputTokens, r.Limits)
	}
	m.cfg.MaxRunCostMicroUSD = r.Limits.MaxRunCostMicroUSD
	m.keepSessionLimit()
	if used.when == KeyNextPrompt {
		rows = append(rows, m.settingsRow("applies"+fromNextPrompt+": ", []string{used.key}))
	}
	if used.when == KeyNextRequest {
		r.NextRequest = append([]string{used.key}, r.NextRequest...)
	}
	switch why {
	case forNewSession:
		if starts := slices.Concat(r.NextRequest, r.WithNew, r.OnReload); len(starts) > 0 {
			rows = append(rows, m.settingsRow("applies to the new session: ", starts))
		}
		r.NextRequest, r.WithNew, r.OnReload, r.OnSwitch = nil, nil, nil, nil
	case forOpenSession:
		if applied := slices.Concat(r.NextRequest, r.OnReload, m.session.Also); len(applied) > 0 {
			rows = append(rows, m.settingsRow("applies from your next message: ", applied))
		}
		r.NextRequest, r.OnReload = nil, nil
	case forOwnChange:
		if len(r.OnReload) > 0 {
			rows = append(rows, m.settingsRow("applies from your next message: ", r.OnReload))
		}
		r.NextRequest, r.OnReload, r.WithNew, r.Restart, r.OnSwitch = nil, nil, nil, nil, nil
	case forSettings:
		if len(r.OnReload) > 0 {
			m.applyDue(r.OnReload)
		}
		if strings.HasPrefix(used.key, providerPrefix) && slices.Contains(r.WithNew, used.key) {
			m.offerDue(m.settingName(used.key))
		}
	}
	if why != forSettings && m.session.Servers != "" {
		rows = append(rows, m.reloadRow("MCP servers: ", []string{m.reveal(m.session.Servers)}))
	}
	if len(r.NextRequest) > 0 {
		rows = append(rows, m.settingsRow("applies from the next request: ", r.NextRequest))
	}
	if len(r.OnReload) > 0 {
		if m.run != nil {
			rows = append(rows, m.settingsRow(atRunEnd+": ", r.OnReload))
		}
	}
	if len(r.WithNew) > 0 {
		rows = append(rows, m.settingsRow("waits for `/new`: ", r.WithNew))
	}
	if len(r.Restart) > 0 {
		rows = append(rows, m.settingsRow("waits for a restart of Zest: ", r.Restart))
	}
	if len(r.OnSwitch) > 0 {
		rows = append(rows, m.settingsRow("applies when you switch to that provider: ", r.OnSwitch))
	}
	return rows
}

func (m *model) reloadRow(label string, parts []string) []cell {
	return []cell{{label, asDetail}, {strings.Join(parts, ", "), asValue}}
}

func (m *model) settingsRow(label string, keys []string) []cell {
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		names = append(names, m.settingName(key))
	}
	return m.reloadRow(label, names)
}

func (m *model) failureText(err error) (text, where string) {
	if fe, ok := errors.AsType[*FileError](err); ok {
		return m.outside().holding(fe.Own, fmt.Sprintf("%s: %s", fe.What, fe.Problem)), "in " + shortPath(m.revealLine(fe.Path), m.home)
	}
	return m.errorText(err), ""
}

func (m *model) commitFailure(err error, outcome string) {
	text, where := m.failureText(err)
	m.commitError(text)
	if where != "" {
		m.commitNote(where, asDetail)
	}
	if outcome != "" {
		m.commitNote(outcome, asDetail)
	}
}

func (m *model) keepSessionOnly() {
	if id, ok := m.cfg.SessionOnly.valueOf(settingModel); ok && m.session.Model != nil && id != m.session.Info.Model {
		if err := m.session.Model.SetModel(m.parent, id); err != nil {
			m.commitWarning("couldn't keep model " + m.reveal(id) + " for this session: " + m.errorText(err))
		} else {
			m.session.Info.Model = id
		}
	}
	if id, ok := m.cfg.SessionOnly.valueOf(settingEffort); ok && id != m.cfg.Effort.Effort() {
		if err := m.cfg.Effort.SetEffort(id); err != nil {
			m.commitWarning("couldn't keep effort " + m.reveal(effortLabel(id)) + " for this session: " + m.errorText(err))
		}
	}
	m.keepSessionLimit()
}

func (m *model) keepSessionLimit() {
	text, ok := m.cfg.SessionOnly.valueOf(settingLimit)
	if !ok || m.session.Limits == nil {
		return
	}
	micro, err := m.cfg.Settings.ParseLimit(text)
	if err != nil {
		m.commitWarning("couldn't keep spending limit " + m.reveal(text) + " for this session: " + m.errorText(err))
		return
	}
	m.session.Limits.SetRunCostLimit(micro)
	m.cfg.MaxRunCostMicroUSD = micro
}

func (m *model) sayMissing() {
	if m.cfg.Themes == nil || m.session.Info.ID == "" {
		return
	}
	missing := m.theme.layout.Missing(m.cfg.Items, m.others.names, m.cfg.Others.Off())
	if len(missing) == 0 {
		return
	}
	names := make([]string, 0, len(missing))
	for _, item := range missing {
		names = append(names, item.Name)
	}
	unsaid, err := m.cfg.Themes.Unsaid(m.theme.Name(), names)
	if err != nil {
		m.commitError("couldn't note which items of theme " + m.reveal(m.theme.Name()) + " are missing: " + m.errorText(err))
	}
	for _, item := range missing {
		if !slices.Contains(unsaid, item.Name) {
			continue
		}
		does, so := " names ", "its place stays empty"
		if item.Hidden {
			does, so = " hides ", "it hides nothing"
		}
		m.commitWarning("theme " + m.reveal(m.theme.Name()) + does + m.revealLine(item.Name) + ", and no item is called that, so " + so + "; Zest's own items are " + strings.Join(screen.ItemNames(m.cfg.Items), ", "))
	}
}
