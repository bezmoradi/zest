package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	panelListKeys   = "↑↓ to move · Enter to choose · Esc to go back"
	panelPickKeys   = "↑↓ to move · Enter to choose · Esc to close"
	panelSwitchKeys = "↑↓ to move · Enter to switch · Esc to close"
	panelForkKeys   = "↑↓ to move · Enter to fork from it · Esc to close"
	panelLimitKeys  = "Spending limit per run in US dollars, 0 for no limit · Enter to save · Esc to go back"
	panelScopeKeys  = "↑↓ and Enter"
	scopeAsk        = "ask"
	scopeSession    = "session"
	scopeDefault    = "default"
	modelDefault    = "the model's default"
	thisSession     = ", this session only"
	limitFieldMax   = 32
	alreadyInUse    = " is already in use"
	savedForNew     = "saved for new sessions"
	fromNextNew     = "from the next /new"
	fromNextPrompt  = " from the next prompt"
	afterRestart    = "after a restart of Zest"
)

type Settings interface {
	File() string
	Warnings(key string) (wrong, foreign string)
	Limit() (string, error)
	SaveLimit(ctx context.Context, dollars string) error
	ValidLimit(dollars string) bool
	ParseLimit(dollars string) (int64, error)
	SaveEffort(ctx context.Context, level string) error
	SaveTheme(ctx context.Context, name string) error
	SaveNotify(ctx context.Context, setting string) error
	SaveVerbosity(ctx context.Context, level string) error
	KeyMarks(ctx context.Context) (map[string]string, error)
	Connection(ctx context.Context, name string) (way *SignIn, key string, err error)
	SaveProvider(ctx context.Context, name string) (ProviderSaved, error)
	Web() (bool, error)
	SaveWeb(ctx context.Context, on bool) error
	SaveBuilder(ctx context.Context, on bool) error
	SavedAutopilot() (bool, error)
	SaveAutopilot(ctx context.Context, on bool) error
	StartAutopilot(on bool)
	SavedReadOnly() (bool, error)
	SaveReadOnly(ctx context.Context, on bool) error
	StartReadOnly(on bool)
	ConfigKeys() ([]ConfigKey, error)
	KeyChoices(key string) []string
	SetKey(ctx context.Context, key, value string) (string, error)
	UnsetKey(ctx context.Context, key string) (bool, error)
	UseKey(key string) (InUse, error)
	ListEntries(key string) ([]string, error)
	AddEntry(ctx context.Context, key, value string) (added, warning string, err error)
	RemoveEntry(ctx context.Context, key, which string) (string, error)
}

type KeyTiming int

const (
	KeyOnReload KeyTiming = iota
	KeyNow
	KeyNextPrompt
	KeyNextRequest
)

type InUse struct {
	When          KeyTiming
	Autopilot     bool
	ReadOnly      bool
	Builder       bool
	Web           bool
	Model         string
	Effort        string
	ExploreModel  string
	PromptHistory int
}

type ProviderChoice struct {
	Name  string
	Label string
}

type settingKind int

const (
	settingKey settingKind = iota
	settingModel
	settingEffort
	settingLimit
	settingTheme
	settingAutopilot
	settingReadOnly
	settingNotify
	settingVerbosity
	settingProvider
	settingWeb
	settingSession
	settingFork
	settingBuilder
	settingRules
	settingRuleText
	settingRuleList
	settingRuleRemove
	settingExtensions
	settingExtensionActions
	settingExtensionPath
	settingExtensionCopy
	settingExtensionName
	settingExtensionKinds
	settingExtensionTools
	settingExtensionPinPath
	settingExtensionConfirm
)

type settingChoice struct {
	value    string
	cols     []string
	opening  string
	note     string
	unusable bool
	cutLast  bool
}

type settingsPanel struct {
	at      string
	filter  lineField
	values  map[string]ConfigKey
	unread  string
	editing bool
	direct  bool
	typed   bool
	use     string
	kind    settingKind
	title   string
	note    string
	about   string
	asks    string
	choices []settingChoice
	pick    int

	stopSaving context.CancelFunc
	top        int
	field      lineField
	text       bool
	pressing   bool
	problem    string
	scope      *scopeQuestion
	key        string
	hooks      bool
	rules      []ruleEntry
	ext        *extensionFlow
	saved      *savedPrompts
	entry      *providerKeyEntry
	connect    *connection
	signedIn   *SignedIn
}

type scopeQuestion struct {
	kind    settingKind
	value   string
	title   string
	choices []settingChoice
	pick    int
	top     int
	text    bool
	note    string
	alone   bool
}

func (m *model) openPicker(kind settingKind) {
	m.openInPanel(func() { m.openList(kind) })
}

func (m *model) openDirect(s setting) {
	m.openInPanel(func() { m.openSetting(s) })
}

func (m *model) openInPanel(open func()) {
	m.panel = &settingsPanel{direct: true}
	open()
	if m.panel != nil && !m.panel.editing {
		m.panel = nil
	}
}

func (m *model) listed(choices []settingChoice, value, what string) bool {
	if pickOf(choices, value) >= 0 {
		return true
	}
	m.using = ""
	names := make([]string, 0, len(choices))
	for _, c := range choices {
		if c.value != "" && !c.unusable {
			names = append(names, m.reveal(c.value))
		}
	}
	text := fmt.Sprintf("%s %s isn't on the list; choose %s", what, m.reveal(value), conversation.JoinOr(names))
	m.commitWrapped(span{glyphError + " ", m.th.danger.Bold(true)}, text, m.th.danger)
	return false
}

func (m *model) modelName(id string) string {
	return m.reveal(m.configuredName(id))
}

func (m *model) configuredName(id string) string {
	for _, c := range m.cfg.Models {
		if c.ID == id {
			return c.Name
		}
	}
	if m.cfg.ModelName != nil {
		return m.cfg.ModelName(id)
	}
	return id
}

func effortLabel(level string) string {
	if level == "" {
		return modelDefault
	}
	return level
}

func (m *model) limitInForce() string {
	return dollarsPerRun(m.cfg.MaxRunCostMicroUSD)
}

func (m *model) savedLimit() (int64, error) {
	saved, err := m.cfg.Settings.Limit()
	if err != nil {
		return 0, err
	}
	return m.cfg.Settings.ParseLimit(saved)
}

func (m *model) limitAndFile() string {
	shown := m.limitInForce()
	_, sessionOnly := m.sessionOnly[settingLimit]
	if sessionOnly {
		shown += thisSession
	}
	saved, err := m.savedLimit()
	switch {
	case err != nil:
		return shown + ", the saved value can't be read: " + m.sanitize(err.Error())
	case saved == m.cfg.MaxRunCostMicroUSD:
		return shown
	case sessionOnly:
		return shown + " (the file says " + dollarsPerRun(saved) + ")"
	}
	return shown + " (the file says " + dollarsPerRun(saved) + ", which waits for /reload)"
}

func dollarsPerRun(microUSD int64) string {
	if microUSD == 0 {
		return "no limit"
	}
	return conversation.FormatDollars(microUSD) + " per run"
}

func limitChosen(microUSD int64) string {
	if microUSD == 0 {
		return "no spending limit"
	}
	return "spending limit " + dollarsPerRun(microUSD)
}

func (m *model) panelKey(k tea.KeyPressMsg) tea.Cmd {
	if m.panel.editing {
		return m.panelEditKey(k)
	}
	m.settingsKey(k)
	return nil
}

func (m *model) openSetting(s setting) {
	if !m.hasScreen(s.kind) {
		m.openKey(s)
		return
	}
	m.panel.show(s.kind, s, s.keyFor(m.cfg.Provider))
	m.openList(s.kind)
	if p := m.panel; p.editing && !p.text && s.kind != settingEffort && s.unsets() {
		p.choices = append(p.choices, unsetChoice(s.kind))
	}
}

func (m *model) openList(kind settingKind) {
	p := m.panel
	p.kind = kind
	switch kind {
	case settingModel:
		p.choices, p.pick = m.modelChoices()
	case settingEffort:
		p.choices = m.effortChoices()
		p.pick = pickOf(p.choices, m.cfg.Effort.Effort())
	case settingTheme:
		choices, err := m.themeChoices()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		p.choices, p.pick = choices, pickOf(choices, m.theme.Name())
		p.note = "theme files go in " + shortPath(m.reveal(m.cfg.Themes.Folder()), m.home)
	case settingAutopilot:
		p.choices = switchChoices()
		if m.autopilotOn {
			p.pick = 1
		}
	case settingReadOnly:
		p.choices = switchChoices()
		if m.readOnly {
			p.pick = 1
		}
	case settingNotify:
		p.choices = notifyChoices()
		p.pick = pickOf(p.choices, m.cfg.Notify.setting)
	case settingVerbosity:
		p.choices = verbosityChoices()
		p.pick = pickOf(p.choices, m.cfg.Verbosity)
	case settingBuilder:
		p.choices = switchChoices()
		if m.builderOn {
			p.pick = 1
		}
		p.note = "builder mode takes effect from the next prompt"
	case settingProvider:
		marks, err := m.cfg.Settings.KeyMarks(m.parent)
		if err != nil {
			p.problem = m.sanitize(err.Error())
		}
		for _, c := range m.cfg.Providers {
			cols := []string{c.Label}
			if mark := marks[c.Name]; mark != "" {
				cols = append(cols, mark)
			}
			p.choices = append(p.choices, settingChoice{value: c.Name, cols: cols})
		}
		slices.SortStableFunc(p.choices, func(a, b settingChoice) int { return byName(a.cols[0], b.cols[0]) })
		p.pick = pickOf(p.choices, m.shownProvider())
		p.note = "a new provider takes effect from the next /new"
	case settingWeb:
		saved, err := m.cfg.Settings.Web()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		p.choices = switchChoices()
		if saved {
			p.pick = 1
		}
		switch {
		case m.session.Web == nil:
			p.note = m.noWebSearch() + "; the setting counts for the other providers"
		case m.session.Web.WebStaysOff():
			p.note = "this session started without the web tools and stays without them; the setting counts for new sessions"
		default:
			p.note = "web search and page reads change" + fromNextPrompt
		}
	case settingFork:
		points, ok := m.forkPoints()
		if !ok {
			return
		}
		for _, pt := range slices.Backward(points) {
			p.choices = append(p.choices, settingChoice{value: strconv.Itoa(pt.N), cols: []string{strconv.Itoa(pt.N), clockUTC(pt.Time), m.sanitize(pt.FirstLine())}, cutLast: true})
		}
		p.title = "Fork from a prompt"
		p.note = "a new session starts with the conversation before the prompt you choose"
	case settingSession:
		mine, shown := m.folderSessions()
		if len(mine) == 0 {
			return
		}
		p.choices = m.sessionChoices(mine)
		p.pick = max(pickOf(p.choices, m.session.Info.ID), 0)
		p.title = "Sessions"
		p.note = "sessions started in " + shown
	case settingLimit:
		saved, err := m.cfg.Settings.Limit()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		p.text = true
		p.field = lineField{limit: limitFieldMax}
		if micro, err := m.cfg.Settings.ParseLimit(saved); err != nil || micro != 0 {
			p.field.set(m.reveal(saved))
		}
	default:
		m.commitFailure(errUnknownSetting, "")
		return
	}
	p.editing = true
}

func switchChoices() []settingChoice {
	return []settingChoice{{value: settingOff, cols: []string{settingOff}}, {value: settingOn, cols: []string{settingOn}}}
}

func (m *model) modelChoices() ([]settingChoice, int) {
	current := m.session.Info.Model
	choices := make([]settingChoice, 0, len(m.cfg.Models)+1)
	for _, c := range m.cfg.Models {
		choices = append(choices, settingChoice{value: c.ID, cols: []string{m.reveal(c.Name), m.reveal(c.About)}})
	}
	if pickOf(choices, current) < 0 {
		choices = append(choices, settingChoice{value: current, cols: []string{m.reveal(current)}})
	}
	return choices, pickOf(choices, current)
}

func (m *model) effortChoices() []settingChoice {
	choices := []settingChoice{{value: "", cols: []string{modelDefault}}}
	for _, level := range m.cfg.EffortLevels(m.session.Info.Model) {
		choices = append(choices, settingChoice{value: level, cols: []string{level}})
	}
	return choices
}

func (m *model) themeChoices() ([]settingChoice, error) {
	themes, err := m.cfg.Themes.List()
	if err != nil {
		return nil, err
	}
	choices := make([]settingChoice, 0, len(themes))
	for _, t := range themes {
		choices = append(choices, settingChoice{value: t.Name, cols: []string{m.reveal(t.Name), m.themeAbout(t)}, unusable: t.Problem != ""})
	}
	slices.SortStableFunc(choices, func(a, b settingChoice) int { return byName(a.value, b.value) })
	return choices, nil
}

func pickOf(choices []settingChoice, value string) int {
	for i, c := range choices {
		if c.value == value {
			return i
		}
	}
	return -1
}

func (m *model) panelEditKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	stroke := k.Keystroke()
	if p.stopSaving != nil {
		if stroke == "esc" || stroke == "ctrl+c" {
			p.stopSaving()
		}
		return nil
	}
	if p.entry != nil {
		return m.providerKeyKey(k)
	}
	if p.connect != nil {
		return m.connectKey(k)
	}
	if p.scope != nil {
		m.scopeKey(stroke)
		return nil
	}
	if p.ext != nil {
		cmd := m.extensionsKey(k)
		return tea.Batch(cmd, m.countExtensionData())
	}
	if p.saved != nil {
		m.promptsKey(k)
		return nil
	}
	if ruleKind(p.kind) && m.rulesKey(stroke) {
		return nil
	}
	if p.pressing {
		return m.shortcutPressed(k)
	}
	if stroke == "esc" || stroke == "ctrl+c" {
		m.panelDone()
		return nil
	}
	if p.text {
		if stroke != "enter" {
			p.field.key(k)
			m.limitEdited()
			return nil
		}
		value := strings.TrimSpace(p.field.text())
		if p.kind == settingKey {
			return m.saveKey(value)
		}
		m.enterLimit(value)
		return nil
	}
	if len(p.choices) == 0 {
		if stroke == "left" && !p.direct {
			m.panelDone()
		}
		return nil
	}
	switch stroke {
	case "left":
		if !p.direct {
			m.panelDone()
		}
	case "up":
		p.pick = (max(p.pick, 0) + len(p.choices) - 1) % len(p.choices)
	case "down":
		p.pick = (p.pick + 1) % len(p.choices)
	case "enter":
		if p.pick >= 0 {
			return m.applySetting(p.kind, p.choices[p.pick].value)
		}
	}
	return nil
}

func (m *model) limitEdited() {
	p := m.panel
	if p.kind == settingLimit && p.problem != "" && m.cfg.Settings.ValidLimit(strings.TrimSpace(p.field.text())) {
		p.problem = ""
	}
}

func (m *model) applySetting(kind settingKind, value string) tea.Cmd {
	if ruleKind(kind) {
		m.ruleChosen(value)
		return nil
	}
	if value == keyDefault {
		return m.saveKey(value)
	}
	switch kind {
	case settingKey:
		return m.saveKey(value)
	case settingAutopilot:
		if m.panel.direct {
			m.panelDone()
			m.autopilotCommand([]string{value})
			return nil
		}
	case settingReadOnly:
		if m.panel.direct {
			m.panelDone()
			return m.readOnlyCommand([]string{value})
		}
		if value == "off" && m.readOnly {
			m.panel = nil
			return m.askLeave(m.leaveInSettings)
		}
	case settingSession:
		m.panelDone()
		return m.resumeCommand([]string{value})
	case settingFork:
		m.panelDone()
		return m.forkCommand([]string{value})
	case settingWeb:
		if err := m.applyWeb(value == "on"); err != nil {
			m.panel.problem = m.sanitize(err.Error())
			return nil
		}
		m.panelDone()
		return nil
	case settingProvider:
		m.chooseConnection(value)
		return nil
	}
	if err := m.chooseSetting(kind, value); err != nil {
		m.panel.problem = m.sanitize(err.Error())
		return nil
	}
	if m.panel != nil && m.panel.scope == nil {
		m.panelDone()
	}
	return nil
}

func (m *model) chooseSetting(kind settingKind, value string) error {
	if isMode(kind) {
		return m.chooseMode(kind, value)
	}
	_, sessionOnly := m.sessionOnly[kind]
	switch m.scopeFor(sessionOnly || m.settingChanged(kind, value)) {
	case scopeAsk:
		if kind == settingTheme && m.cfg.Themes != nil {
			if _, err := m.cfg.Themes.Load(value); err != nil {
				return err
			}
		}
		m.askScope(kind, value)
		return nil
	case scopeSession:
		return m.applyScoped(kind, value, false)
	}
	return m.applyScoped(kind, value, true)
}

func (m *model) scopeFor(changed bool) string {
	switch {
	case m.cfg.Scope == scopeSession:
		return scopeSession
	case m.cfg.Scope == scopeDefault || !changed:
		return scopeDefault
	}
	return scopeAsk
}

func (m *model) settingChanged(kind settingKind, value string) bool {
	switch kind {
	case settingModel:
		return value != m.session.Info.Model || m.next != ""
	case settingEffort:
		return value != m.cfg.Effort.Effort()
	case settingTheme:
		return value != m.theme.Name()
	case settingNotify:
		return value != m.cfg.Notify.setting
	case settingVerbosity:
		return value != m.cfg.Verbosity
	case settingBuilder:
		return value != onOff(m.builderOn)
	case settingLimit:
		micro, err := m.cfg.Settings.ParseLimit(value)
		return err == nil && micro != m.cfg.MaxRunCostMicroUSD
	}
	return false
}

func (m *model) applyScoped(kind settingKind, value string, save bool) error {
	if isMode(kind) {
		return m.applyMode(kind, value, modeWriteOf(save))
	}
	if err := m.applySettingScope(kind, value, save); err != nil {
		return err
	}
	if save {
		delete(m.sessionOnly, kind)
		return nil
	}
	if m.sessionOnly == nil {
		m.sessionOnly = map[settingKind]string{}
	}
	m.sessionOnly[kind] = value
	return nil
}

func (m *model) applySettingScope(kind settingKind, value string, save bool) error {
	switch kind {
	case settingModel:
		return m.applyModel(value, save)
	case settingEffort:
		return m.applyEffort(value, save)
	case settingTheme:
		return m.applyTheme(value, save)
	case settingNotify:
		return m.applyNotify(value, save)
	case settingVerbosity:
		return m.applyVerbosity(value, save)
	case settingBuilder:
		return m.applyBuilder(value, save)
	case settingLimit:
		return m.applyLimit(value, save)
	}
	return errUnknownSetting
}

func (m *model) askScope(kind settingKind, value string) {
	alone := m.panel == nil
	if alone {
		m.panel = &settingsPanel{direct: true, editing: true, kind: kind, use: m.takeUse()}
	}
	p := m.panel
	p.scope = &scopeQuestion{kind: kind, value: value, title: m.scopeTitle(kind, value), choices: p.choices, pick: p.pick, top: p.top, text: p.text, note: p.note, alone: alone}
	p.choices = []settingChoice{
		{value: scopeDefault, cols: []string{"save as the default for this session and new ones"}},
		{value: scopeSession, cols: []string{"this session only"}},
	}
	p.pick, p.top, p.text, p.note, p.problem = 0, 0, false, "", ""
	if isMode(kind) {
		p.pick = pickOf(p.choices, scopeSession)
	}
}

func (m *model) scopeTitle(kind settingKind, value string) string {
	label := settingOfKind(kind).name + " "
	switch kind {
	case settingModel:
		return label + m.modelName(value)
	case settingEffort:
		return label + effortLabel(value)
	case settingLimit:
		if micro, err := m.cfg.Settings.ParseLimit(value); err == nil {
			chosen := limitChosen(micro)
			return strings.ToUpper(chosen[:1]) + chosen[1:]
		}
	}
	return label + m.reveal(value)
}

func (m *model) scopeKey(stroke string) {
	p := m.panel
	q := p.scope
	switch stroke {
	case "esc", "ctrl+c":
		m.scopeBack()
	case "left":
		if !q.alone {
			m.scopeBack()
		}
	case "up", "down":
		p.pick = 1 - p.pick
	case "enter":
		save := p.choices[p.pick].value == scopeDefault
		m.scopeBack()
		var err error
		m.counted(p.use, func() {
			if err = m.applyScoped(q.kind, q.value, save); err != nil {
				m.using = ""
			}
		})
		if err != nil {
			if m.panel == nil {
				m.commitFailure(err, "")
				return
			}
			m.panel.problem = m.sanitize(err.Error())
			return
		}
		if m.panel != nil {
			m.panelDone()
		}
	}
}

func (m *model) scopeBack() {
	p := m.panel
	q := p.scope
	if q.alone {
		m.panel = nil
		return
	}
	p.scope = nil
	p.choices, p.pick, p.top, p.text, p.note = q.choices, q.pick, q.top, q.text, q.note
}

func sessionLine(when string) string {
	if when == alreadyInUse {
		return when
	}
	return when + thisSession
}

func (m *model) panelDone() {
	if m.panel.direct {
		m.panel = nil
		return
	}
	m.panel.editing, m.panel.problem, m.panel.connect, m.panel.signedIn = false, "", nil, nil
	if err := m.readSettings(m.panel); err != nil {
		m.panel = nil
		m.commitFailure(err, "")
	}
}

func (m *model) applyModel(id string, save bool) error {
	if m.session.Model == nil || (save && m.cfg.SaveModel == nil) {
		return errors.New("the model can't be changed in this session")
	}
	when := " from the next request"
	if id == m.session.Info.Model && m.next == "" {
		when = alreadyInUse
	}
	if err := m.useModel(id); err != nil {
		return err
	}
	untold := ""
	if m.releaseIfLifted() {
		untold = m.holdUntold(agentdomain.WakeAfterSwitch)
	}
	if !save {
		m.commitChoice(when, span{"model ", m.th.muted}, span{m.friendlyModel(id), m.th.plain}, span{sessionLine(when), m.th.muted})
		m.tellHeld(untold)
		return nil
	}
	saveModel := m.cfg.SaveModel
	m.saveChoice(when, []span{{"model ", m.th.muted}, {m.friendlyModel(id), m.th.plain}}, func(ctx context.Context) error { return saveModel(ctx, id) }).then(func() { m.tellHeld(untold) })
	return nil
}

func (m *model) useModel(id string) error {
	if err := m.takesEffort(id, m.cfg.Effort.Effort()); err != nil {
		return fmt.Errorf("couldn't switch the model: %w; change it with /effort first", err)
	}
	if err := m.session.Model.SetModel(m.parent, id); err != nil {
		return fmt.Errorf("couldn't switch the model: %w", err)
	}
	m.session.Info.Model, m.next = id, ""
	return nil
}

func (m *model) takesEffort(id, level string) error {
	if problem := conversation.EffortProblem(m.reveal(id), level, m.cfg.EffortLevels(id)); problem != "" {
		return errors.New(problem)
	}
	return nil
}

func (m *model) useEffort(level string) error {
	if err := m.takesEffort(m.session.Info.Model, level); err != nil {
		return err
	}
	if helper := m.session.ExploreModel; helper != "" {
		if err := m.takesEffort(helper, level); err != nil {
			return fmt.Errorf("%s %w", exploreModelKey, err)
		}
	}
	return m.cfg.Effort.SetEffort(level)
}

func (m *model) applyEffort(level string, save bool) error {
	if m.cfg.Settings == nil {
		return errors.New("the effort can't be changed in this session")
	}
	when := " from the next request"
	if level == m.cfg.Effort.Effort() {
		when = alreadyInUse
	}
	if err := m.useEffort(level); err != nil {
		return fmt.Errorf("couldn't change the effort: %w", err)
	}
	shown := "effort " + effortLabel(level)
	if level == "" {
		shown = "effort: " + modelDefault
	}
	if !save {
		m.commitChoice(when, span{m.reveal(shown), m.th.plain}, span{sessionLine(when), m.th.muted})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []span{{m.reveal(shown), m.th.plain}}, func(ctx context.Context) error { return settings.SaveEffort(ctx, level) })
	return nil
}

func (m *model) commitChoice(when string, parts ...span) {
	if when == alreadyInUse {
		m.commitInfo(parts)
		return
	}
	m.commitDone(parts)
}

func savedLine(when string) string {
	if when == alreadyInUse {
		return when + ", and is " + savedForNew
	}
	return when + ", and " + savedForNew
}

func (m *model) enterLimit(text string) {
	if err := m.chooseLimit(text); err != nil {
		m.panel.problem = m.sanitize(err.Error())
		return
	}
	if m.panel.scope == nil {
		m.panelDone()
	}
}

func (m *model) chooseLimit(text string) error {
	if text == "" {
		text = "0"
	}
	if _, err := m.cfg.Settings.ParseLimit(text); err != nil {
		return err
	}
	return m.chooseSetting(settingLimit, text)
}

func (m *model) applyLimit(text string, save bool) error {
	micro, err := m.cfg.Settings.ParseLimit(text)
	if err != nil {
		return err
	}
	if m.session.Limits == nil {
		return errors.New("the spending limit can't be changed in this session")
	}
	m.session.Limits.SetRunCostLimit(micro)
	m.cfg.MaxRunCostMicroUSD = micro
	when := " from the next request"
	if !save {
		m.commitDone([]span{{limitChosen(micro), m.th.plain}, {sessionLine(when), m.th.muted}})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []span{{limitChosen(micro), m.th.plain}}, func(ctx context.Context) error { return settings.SaveLimit(ctx, text) })
	return nil
}

func (m *model) shownProvider() string {
	if m.providerNext != "" {
		return m.providerNext
	}
	return m.cfg.Provider
}

func (m *model) providerLabel(name string) string {
	for _, c := range m.cfg.Providers {
		if c.Name == name {
			return c.Label
		}
	}
	return m.reveal(name)
}

func (m *model) providerRow() string {
	if m.providerNext != "" && m.providerNext != m.cfg.Provider {
		return m.providerLabel(m.providerNext) + ", " + fromNextNew
	}
	if m.wayNext {
		return m.providerLabel(m.cfg.Provider) + ", another way to connect " + fromNextNew
	}
	if m.cfg.Plan.Name != "" {
		return m.providerLabel(m.cfg.Provider) + separator + m.cfg.Plan.Name
	}
	return m.providerLabel(m.cfg.Provider)
}

func (m *model) switchProvider(to *ProviderSwitch) {
	if to == nil {
		return
	}
	m.cfg.Provider = to.Name
	m.cfg.Models = to.Models
	m.cfg.FindModel = to.FindModel
	m.cfg.Settings = to.Settings
	m.cfg.EffortLevels = to.EffortLevels
	m.cfg.Effort = to.Effort
	m.cfg.Attach = to.Attach
	m.cfg.CostUnseen, m.cfg.Plan = to.CostUnseen, to.Plan
	m.providerNext, m.wayNext = "", false
	delete(m.sessionOnly, settingModel)
	delete(m.sessionOnly, settingEffort)
}

func (m *model) noteSaved(key string) (fileWrong bool) {
	wrong, foreign := m.cfg.Settings.Warnings(key)
	for _, text := range []string{wrong, foreign} {
		if text != "" {
			m.commitWarning(m.sanitize(text))
		}
	}
	return wrong != ""
}

func (m *model) panelLeft(p *settingsPanel) {
	if m.panel == p {
		m.panelDone()
	}
}

func (m *model) noWebSearch() string {
	return "Zest has no web search with " + m.providerLabel(m.cfg.Provider)
}

func (m *model) webRow() string {
	saved, err := m.cfg.Settings.Web()
	if err != nil {
		return cantBeRead
	}
	if m.session.Web == nil {
		return "not with " + m.providerLabel(m.cfg.Provider)
	}
	if saved != m.cfg.Web {
		return onOff(saved) + ", " + afterRestart
	}
	return onOff(saved)
}

func (m *model) useWeb(on bool) (bool, error) {
	if m.session.Web == nil {
		return false, errors.New(m.noWebSearch())
	}
	reaches, err := m.session.Web.SetWeb(on)
	if err != nil {
		return false, fmt.Errorf("couldn't switch web search: %w", err)
	}
	m.cfg.Web = on
	return reaches, nil
}

func (m *model) applyWeb(on bool) error {
	settings := m.cfg.Settings
	save := func(ctx context.Context) error { return settings.SaveWeb(ctx, on) }
	if m.session.Web == nil {
		m.cfg.Web = on
		m.saveChoice("", []span{{"web search " + onOff(on), m.th.plain}}, save).then(func() { m.commitNotice(m.noWebSearch() + ", so the setting has no effect here") })
		return nil
	}
	when := fromNextPrompt
	if on == m.cfg.Web {
		when = alreadyInUse
	}
	reaches, err := m.useWeb(on)
	if err != nil {
		return err
	}
	row := []span{{"web search " + onOff(on), m.th.plain}}
	if !reaches {
		m.saveChoice("", row, save).then(func() { m.commitNotice(agentdomain.WebStaysOffNotice) })
		return nil
	}
	m.saveChoice(when, row, save)
	return nil
}

func (m *model) applyTheme(name string, save bool) error {
	if m.cfg.Themes == nil || m.cfg.Settings == nil {
		return errors.New("the theme can't be changed in this session")
	}
	when := " now"
	if name == m.theme.Name() {
		when = alreadyInUse
	}
	t, err := m.cfg.Themes.Load(name)
	if err != nil {
		return err
	}
	m.setTheme(t)
	if !save {
		m.commitChoice(when, span{"theme " + m.reveal(name), m.th.plain}, span{sessionLine(when), m.th.muted})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []span{{"theme " + m.reveal(name), m.th.plain}}, func(ctx context.Context) error { return settings.SaveTheme(ctx, name) })
	return nil
}

func (m *model) panelLines() []string {
	th := m.th
	p := m.panel
	if p.ext != nil {
		return m.extensionLines()
	}
	if p.saved != nil {
		return m.promptsLines()
	}
	if p.entry != nil {
		return m.providerKeyLines()
	}
	if m.panel.connect != nil {
		return m.connectLines()
	}
	if !p.editing {
		return m.settingsLines()
	}
	var lines []string
	if p.text {
		keys := panelLimitKeys
		switch p.kind {
		case settingKey:
			head := []span{{p.title, th.strong}}
			if p.note != "" {
				head = append(head, span{separator + p.note, th.muted})
			}
			lines = append(lines, inMargin(head, m.width)...)
			keys = p.asks + panelKeyText
		case settingRuleText:
			lines = append(lines, inMargin([]span{{p.title, th.strong}}, m.width)...)
			keys = panelRuleText
			if p.hooks {
				keys = panelHookText
			}
		}
		lines = append(lines, inMargin([]span{{keys, th.muted}}, m.width)...)
		lines = append(lines, spans(span{glyphUser + " ", th.accentRegular})+p.field.view(m.width-2, th.plain.Reverse(true)))
	} else {
		keys := panelListKeys
		switch {
		case p.pressing:
			keys = m.shortcutHead()
		case p.scope != nil && p.scope.alone:
			keys = panelScopeKeys + " · Esc to close"
		case p.scope != nil:
			keys = panelScopeKeys + " · Esc to go back"
		case p.kind == settingSession:
			keys = panelSwitchKeys
		case p.kind == settingFork:
			keys = panelForkKeys
		case p.kind == settingRuleList || p.kind == settingRuleRemove:
			keys = panelListKeys
		case p.direct:
			keys = panelPickKeys
		}
		title := p.title
		if p.scope != nil {
			title = p.scope.title
		}
		head := inMargin([]span{{title, th.strong}, {separator + keys, th.muted}}, m.width)
		lines = append(lines, head...)
		if len(p.choices) > 0 {
			lines = append(lines, m.visibleChoices(choiceRows(th, p.choices, p.pick, m.width), len(head))...)
		}
	}
	lines = append(lines, m.panelFoot(len(lines))...)
	if p.problem != "" {
		lines = append(lines, problemRows(th, p.problem, m.width)...)
	}
	return lines
}

func (m *model) panelFoot(used int) []string {
	p := m.panel
	var foot []string
	if p.note != "" && !p.text {
		foot = inMargin([]span{{p.note, m.th.muted}}, m.width)
	}
	if p.about == "" || p.scope != nil {
		return foot
	}
	about := inMargin([]span{{p.key + separator + p.about, m.th.muted}}, m.width)
	if m.approvalRoom()-used-len(foot)-len(about) < 0 {
		return foot
	}
	return append(foot, about...)
}

func (m *model) visibleChoices(rows rowList, head int) []string {
	p := m.panel
	reserved := head + len(m.panelFoot(head+min(len(rows.drawn), fewestRows)))
	if p.problem != "" {
		reserved += len(problemRows(m.th, p.problem, m.width))
	}
	shown, hidden, top := rows.marked(p.pick, p.top, m.approvalRoom()-reserved)
	p.top = top
	return append(shown, hidden.lines(m.th, m.width)...)
}

type rowList struct {
	drawn [][]string
	draw  func(int) []string
}

func newRowList(count int, draw func(int) []string) rowList {
	return rowList{drawn: make([][]string, count), draw: draw}
}

func (l rowList) row(i int) []string {
	if l.drawn[i] == nil {
		l.drawn[i] = l.draw(i)
	}
	return l.drawn[i]
}

func (l rowList) all() []string {
	var lines []string
	for i := range l.drawn {
		lines = append(lines, l.row(i)...)
	}
	return lines
}

func (l rowList) firstWithin(room, last, first int) int {
	used := len(l.row(last))
	for last > first && used+len(l.row(last-1)) <= room {
		last--
		used += len(l.row(last))
	}
	return last
}

func (l rowList) endsWithin(room, first int) bool {
	used := 0
	for i := first; i < len(l.drawn); i++ {
		if used += len(l.row(i)); used > room {
			return false
		}
	}
	return true
}

type hiddenRows struct {
	above, below int
}

func (h hiddenRows) lines(th theme, width int) []string {
	var marks []string
	if h.above > 0 {
		marks = append(marks, fmt.Sprintf("↑ %d more", h.above))
	}
	if h.below > 0 {
		marks = append(marks, fmt.Sprintf("↓ %d more", h.below))
	}
	if len(marks) == 0 {
		return nil
	}
	return []string{fit(spans(span{sideMargin, th.plain}, span{strings.Join(marks, separator), th.muted}), width)}
}

func (l rowList) marked(pick, top, room int) ([]string, hiddenRows, int) {
	if room > 1 && !l.endsWithin(room, 0) {
		shown, hidden, first := l.window(pick, top, room-1)
		if len(shown) < room {
			return shown, hidden, first
		}
	}
	shown, _, first := l.window(pick, top, room)
	return shown, hiddenRows{}, first
}

func (l rowList) window(pick, top, room int) ([]string, hiddenRows, int) {
	room = max(room, 1)
	last := len(l.drawn) - 1
	pick = min(max(pick, 0), last)
	top = l.firstWithin(room, pick, min(top, pick))
	if l.endsWithin(room, top) {
		top = l.firstWithin(room, last, 0)
	}
	var out []string
	next := top
	for ; next <= last; next++ {
		row := l.row(next)
		if len(out) > 0 && len(out)+len(row) > room {
			break
		}
		out = append(out, row...)
	}
	return out, hiddenRows{above: top, below: len(l.drawn) - next}, top
}

func (l rowList) steady(pick, top, room int) ([]string, int) {
	shown, _, first := l.window(pick, top, room)
	return l.settled(shown, room), first
}

func (l rowList) settled(shown []string, room int) []string {
	if len(shown) > 0 && shown[0] == "" {
		shown = shown[1:]
	}
	for !l.endsWithin(room, 0) && len(shown) < room {
		shown = append(shown, "")
	}
	return shown
}

const (
	minWrappedColumn = 16
	choiceGap        = 3
)

func choiceWidths(choices []settingChoice, width int) (widths []int, wrapped int, stacked bool) {
	for _, c := range choices {
		for i, col := range c.cols {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], cellWidth(col))
		}
	}
	total := choicesWidth(widths)
	wrapped = -1
	if total <= width || len(widths) < 2 || choices[0].cutLast {
		return widths, wrapped, false
	}
	last := max(len(widths)-2, 1)
	for i := 1; i <= last; i++ {
		if wrapped < 0 || widths[i] > widths[wrapped] {
			wrapped = i
		}
	}
	if widths[wrapped]-(total-width) < minWrappedColumn {
		return widths, -1, true
	}
	widths[wrapped] -= total - width
	return widths, wrapped, false
}

func choicesWidth(widths []int) int {
	total := 2 + choiceGap*max(len(widths)-1, 0)
	for _, w := range widths {
		total += w
	}
	return total
}

func choiceRows(th theme, choices []settingChoice, pick, width int) rowList {
	widths, wrapped, stacked := choiceWidths(choices, width)
	return newRowList(len(choices), func(i int) []string {
		c := choices[i]
		lead, style := span{"  ", th.plain}, th.plain
		if i == pick {
			lead, style = span{glyphUser + " ", th.accentRegular}, th.accentRegular
		}
		if stacked {
			row := stackedChoiceRow(th, c.cols, lead, span{c.cols[0], style}, width)
			row = append(row, openingRow(th, c.opening, width)...)
			return append(row, stackedLines(th, c.note, width)...)
		}
		beside := width-choicesWidth(widths) >= choiceGap+minWrappedColumn
		cells := make([][]string, len(c.cols))
		height := 1
		for j, col := range c.cols {
			cells[j] = []string{col}
			if j == wrapped {
				cells[j] = wrapLines(col, widths[j])
			}
			height = max(height, len(cells[j]))
		}
		row := make([]string, 0, height)
		for line := range height {
			parts := []span{lead}
			if line > 0 {
				parts = []span{{"  ", th.plain}}
			}
			for j, cell := range cells {
				text := ""
				if line < len(cell) {
					text = cell[line]
				}
				s := th.muted
				if j == 0 {
					s = style
				}
				if j < len(cells)-1 {
					text += strings.Repeat(" ", max(widths[j]-cellWidth(text), 0)+choiceGap)
				}
				parts = append(parts, span{text, s})
			}
			if line == 0 && beside && c.opening != "" {
				last := len(cells) - 1
				parts = append(parts, span{strings.Repeat(" ", widths[last]-cellWidth(cells[last][0])+choiceGap) + c.opening, th.muted})
			}
			row = append(row, fit(spans(parts...), width))
		}
		if !beside {
			row = append(row, openingRow(th, c.opening, width)...)
		}
		if c.note != "" {
			row = append(row, noteRows(th, c.note, 2+widths[0]+choiceGap, width)...)
		}
		return row
	})
}

const stackedChoiceIndent = "    "

func noteRows(th theme, note string, indent, width int) []string {
	indent = min(indent, max(width-minWrappedColumn, 0))
	pad := strings.Repeat(" ", indent)
	var rows []string
	for _, line := range wrapLines(note, max(width-indent, 1)) {
		rows = append(rows, fit(spans(span{pad + line, th.muted}), width))
	}
	return rows
}

func stackedChoiceRow(th theme, cols []string, lead, name span, width int) []string {
	row := []string{fit(spans(lead, name), width)}
	for _, col := range cols[1:] {
		row = append(row, stackedLines(th, col, width)...)
	}
	return row
}

func stackedLines(th theme, text string, width int) []string {
	if text == "" {
		return nil
	}
	var rows []string
	for _, line := range wrapLines(text, max(width-len(stackedChoiceIndent), 1)) {
		rows = append(rows, fit(spans(span{stackedChoiceIndent + line, th.muted}), width))
	}
	return rows
}

func openingRow(th theme, text string, width int) []string {
	if text == "" {
		return nil
	}
	return []string{fit(spans(span{stackedChoiceIndent + text, th.muted}), width)}
}
