package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	panelSwitchKeys = keysEnterTo + "switch" + separator
	panelForkKeys   = keysMove + separator + keysEnterTo + "fork from it" + separator + keysClose
	panelLimitKeys  = "US dollars per run, 0 for no limit" + separator + keysSave
	scopeAsk        = "ask"
	scopeSession    = "session"
	scopeDefault    = "default"
	modelDefault    = "the model's default"
	thisSession     = ", this session only"
	limitFieldMax   = 32
	alreadyInUse    = " is already in use"
	savedForNew     = "saved for new sessions"
	fromNextNew     = "from the next session"
	anotherWayNext  = "another way to connect " + fromNextNew
	fromNextPrompt  = " from the next prompt"
)

type Settings interface {
	File() string
	Warnings(key string) (wrong, foreign error)
	Limit() (string, error)
	SaveLimit(ctx context.Context, dollars string) error
	ValidLimit(dollars string) bool
	ParseLimit(dollars string) (int64, error)
	SaveEffort(ctx context.Context, level string) error
	SaveTheme(ctx context.Context, name string) error
	SaveNotify(ctx context.Context, setting string) error
	SaveVerbosity(ctx context.Context, level string) error
	ProviderList(ctx context.Context) ([]ProviderChoice, error)
	ServerSetup() ServerSetup
	ServerToRemove(name string) (ServerRemoval, error)
	ModelToTest(model string) (*OpenServer, error)
	SizeToAsk(model string, again bool) *SizeQuestion
	KeyToChange(ctx context.Context, provider string) (KeyChange, error)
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
	DefaultOf(key string) (ConfigKey, error)
	SetKey(ctx context.Context, key, value string) (string, error)
	UnsetKey(ctx context.Context, key string) (KeyUnset, error)
	UseKey(key string) (InUse, error)
	ListEntries(key string) ([]string, error)
	Hooks() (hooks []agentdomain.Hook, labels []string, err error)
	AddEntry(ctx context.Context, key, value string) (EntryChange, error)
	RemoveEntry(ctx context.Context, entry SavedEntry) (EntryChange, error)
	RemoveEvery(ctx context.Context, key, label string) (EntryChange, error)
	SavedRules() (permission.Rules, error)
	TurnAskKind(ctx context.Context, name string, on bool) (AskKindTurned, error)
	MCPServers() ([]MCPServer, error)
	TurnMCPServer(ctx context.Context, name string, on bool) (wrote bool, err error)
	CommandTools() ([]CommandTool, error)
}

type EntryChange struct {
	Label   string
	Warning string
	Wrote   bool
}

type KeyUnset struct {
	Wrote bool
	Used  bool
}

type AskKindTurned struct {
	Said  string
	Wrote bool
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
	BuilderModel  string
	PromptHistory int
}

type ProviderChoice struct {
	Name   string
	Label  string
	Mark   string
	Server bool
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
	settingAskKinds
	settingServers
	settingTools
	settingScreen
	settingScreenText
	settingScreenChoice
	settingOther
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
	row      screen.Record
	unusable bool
	search   string
	refusal  string
}

func choiceOf(value, name string, about ...string) settingChoice {
	row := screen.Record{Name: name}
	if last := len(about) - 1; last >= 0 {
		row.Values, row.Text = details(about[:last]...), details(about[last])
	}
	return settingChoice{value: value, row: row}
}

func choiceList(th theme, width int, choices []settingChoice, pick int) *list {
	rows := make([]screen.Record, 0, len(choices))
	for _, c := range choices {
		rows = append(rows, c.row)
	}
	return &list{th: th.inList(), width: width, rows: rows, pick: pick}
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
	name    string
	title   string
	note    string
	asks    string
	choices []settingChoice
	find    *choiceFilter
	pick    int

	stopSaving  context.CancelFunc
	top         int
	field       lineField
	text        bool
	pressing    bool
	problem     string
	scope       *scopeQuestion
	key         string
	screen      func() listScreen
	safety      bool
	back        int
	chosen      screen.Record
	actions     actions
	facts       []screen.Value
	factRows    []screen.Record
	other       *otherScreen
	past        int
	more        bool
	answer      string
	entered     func(text string)
	blank       bool
	ext         *extensionFlow
	saved       *savedPrompts
	entry       *providerKeyEntry
	connect     *connection
	signedIn    *SignedIn
	server      *serverForm
	serverDone  func(form *serverForm) tea.Cmd
	serverStart tea.Cmd
	serverLeft  func()
	removing    *serverRemoval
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
	names := make([]string, 0, len(choices))
	for _, c := range choices {
		if c.value != "" && !c.unusable {
			names = append(names, m.reveal(c.value))
		}
	}
	text := fmt.Sprintf("%s %s isn't on the list; choose %s", what, m.reveal(value), conversation.JoinOr(names))
	m.commitError(text)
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
	sessionOnly := m.cfg.SessionOnly.has(settingLimit)
	if sessionOnly {
		shown += thisSession
	}
	saved, err := m.savedLimit()
	switch {
	case err != nil:
		return shown + ", the saved value can't be read: " + m.errorText(err)
	case saved == m.cfg.MaxRunCostMicroUSD:
		return shown
	case sessionOnly:
		return shown + " (the file says " + dollarsPerRun(saved) + ")"
	}
	return shown + " (the file says " + dollarsPerRun(saved) + ", which waits for `/reload`)"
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
		m.addDefault(s)
	}
	if p := m.panel; p.listsModels() {
		p.find = filterOf(p.choices)
	}
}

func (m *model) openList(kind settingKind) {
	p := m.panel
	p.kind = kind
	switch kind {
	case settingModel:
		p.choices = m.modelChoices()
		p.pick = pickOf(p.choices, m.session.Info.Model)
		p.note = m.providerWaiting()
		m.wantsModels = true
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
		p.noteNow(m.reveal(m.theme.Name()))
	case settingAutopilot:
		p.choices = switchChoices()
		if m.autopilotOn {
			p.pick = 1
		}
		p.noteNow(m.modeRow(kind))
	case settingReadOnly:
		p.choices = switchChoices()
		if m.readOnly {
			p.pick = 1
		}
		p.noteNow(m.modeRow(kind))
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
		if listed, err := m.cfg.Settings.ProviderList(m.parent); err != nil {
			p.problem = m.errorText(err)
		} else {
			m.cfg.Providers = listed
		}
		for _, c := range m.cfg.Providers {
			choice := choiceOf(c.Name, c.Label)
			if c.Mark != "" {
				choice = choiceOf(c.Name, c.Label, m.reveal(c.Mark))
			}
			p.choices = append(p.choices, choice)
		}
		slices.SortStableFunc(p.choices, func(a, b settingChoice) int { return byName(a.row.Name, b.row.Name) })
		p.choices = append(p.choices, choiceOf(serverRowValue, serverRowName, serverRowAbout))
		p.pick = pickOf(p.choices, m.shownProvider())
		m.noteProviderInUse()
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
		p.note = "web search and page reads change" + fromNextPrompt
		if m.session.Web == nil {
			p.note = m.noWebSearch() + "; the setting counts for the other providers"
		} else {
			p.noteNow(m.webRow())
		}
	case settingAskKinds:
		m.showScreen(m.askKindsScreen)
	case settingServers:
		m.showScreen(m.serversScreen)
	case settingTools:
		m.showScreen(m.toolsScreen)
	case settingFork:
		points, ok := m.forkPoints()
		if !ok {
			return
		}
		for _, pt := range slices.Backward(points) {
			p.choices = append(p.choices, choiceOf(strconv.Itoa(pt.N), strconv.Itoa(pt.N), timeShown(pt.Time, time.Now()), m.prose(pt.FirstLine())))
		}
		p.note = "a new session starts with the conversation before the prompt you choose"
	case settingSession:
		mine, shown := m.folderSessions()
		if len(mine) == 0 {
			return
		}
		p.choices = m.sessionChoices(mine)
		p.find = filterOf(p.choices)
		p.pick = max(pickOf(p.choices, m.session.Info.ID), 0)
		p.note = "sessions started in " + shown
	case settingLimit:
		saved, err := m.cfg.Settings.Limit()
		if err != nil {
			m.commitFailure(err, "")
			return
		}
		p.text = true
		p.field = lineField{limit: limitFieldMax}
		micro, err := m.cfg.Settings.ParseLimit(saved)
		if err != nil || micro != 0 {
			p.field.set(m.typable(saved))
		}
		if err != nil || micro != m.cfg.MaxRunCostMicroUSD {
			p.note = nowPrefix + m.limitInForce()
		}
	default:
		m.commitFailure(errUnknownSetting, "")
		return
	}
	p.editing = true
}

func switchChoices() []settingChoice {
	return []settingChoice{choiceOf(settingOff, settingOff), choiceOf(settingOn, settingOn)}
}

func (m *model) effortChoices() []settingChoice {
	choices := []settingChoice{choiceOf("", modelDefault)}
	for _, level := range m.cfg.EffortLevels(m.session.Info.Model) {
		choices = append(choices, choiceOf(level, level))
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
		choice := choiceOf(t.Name, m.reveal(t.Name), m.themeAbout(t))
		choice.unusable = t.Problem != ""
		choices = append(choices, choice)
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
	stroke := strokeOf(k)
	if p.stopSaving != nil {
		if stroke == "esc" || stroke == "ctrl+c" {
			p.stopSaving()
		}
		return nil
	}
	if p.server != nil {
		return m.serverPressed(k)
	}
	if p.entry != nil {
		return m.providerKeyKey(k)
	}
	if p.removing != nil {
		m.removalKey(k)
		return nil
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
	if p.other != nil {
		return m.otherScreenKey(stroke)
	}
	if p.screen != nil {
		return m.screenKey(k)
	}
	if p.pressing {
		return m.shortcutPressed(k)
	}
	if m.filters() && p.filterKey(k) {
		return nil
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
			return m.applySetting(settingKey, value)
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
	p.pick, _ = moved(stroke, p.pick, len(p.choices))
	p.answer = ""
	switch stroke {
	case "left":
		if !p.direct {
			m.panelDone()
		}
	case "k":
		if p.kind == settingProvider && p.pick >= 0 && p.choices[p.pick].value != serverRowValue {
			m.changeProviderKey(p.choices[p.pick].value)
		}
	case "x":
		if p.kind == settingProvider && p.pick >= 0 && p.choices[p.pick].value != serverRowValue {
			m.askToRemove(p.choices[p.pick].value)
		}
	case "enter":
		if p.pick >= 0 {
			if why := p.choices[p.pick].refusal; why != "" {
				p.problem = why
				return nil
			}
			return m.applySetting(p.kind, p.choices[p.pick].value)
		}
	}
	return nil
}

func (p *settingsPanel) factKey(stroke string) bool {
	was := p.past
	var scrolls bool
	p.past, scrolls = pastTheRows(stroke, p.past, p.more)
	return scrolls || was > 0 && stroke == "enter"
}

func (m *model) limitEdited() {
	p := m.panel
	if p.kind == settingLimit && p.problem != "" && m.cfg.Settings.ValidLimit(strings.TrimSpace(p.field.text())) {
		p.problem = ""
	}
}

func (m *model) applySetting(kind settingKind, value string) tea.Cmd {
	if value == keyDefault {
		return m.saveKey(value)
	}
	if m.waitsForRun(m.panel.key) {
		m.panel.problem = keyDuringRun
		return nil
	}
	if kind == settingModel || kind == settingKey && namesModel(m.panel.key) && value != "" && value != keyDefault {
		return m.testedFirst(value, func() tea.Cmd { return m.applyTested(kind, value) })
	}
	return m.applyTested(kind, value)
}

func (m *model) applyTested(kind settingKind, value string) tea.Cmd {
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
		return m.sessionPicked(value)
	case settingFork:
		m.panelDone()
		return m.forkCommand([]string{value})
	case settingWeb:
		if err := m.applyWeb(value == "on"); err != nil {
			m.panel.problem = m.errorText(err)
			return nil
		}
		m.panelDone()
		return nil
	case settingProvider:
		if value == serverRowValue {
			m.addServer()
			return nil
		}
		m.chooseConnection(value)
		return nil
	}
	if err := m.chooseSetting(kind, value); err != nil {
		m.panel.problem = m.errorText(m.inNames(err))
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
	sessionOnly := m.cfg.SessionOnly.has(kind)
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
		return value != m.session.Info.Model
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
		m.cfg.SessionOnly.drop(kind)
		return nil
	}
	m.cfg.SessionOnly.set(kind, value)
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
	p.scope = &scopeQuestion{kind: kind, value: value, title: m.scopeTitle(kind, value, m.panel.use != ""), choices: p.choices, pick: p.pick, top: p.top, text: p.text, note: p.note, alone: alone}
	p.choices = []settingChoice{
		choiceOf(scopeDefault, "save as the default for this session and new ones"),
		choiceOf(scopeSession, "this session only"),
	}
	p.pick, p.top, p.text, p.note, p.problem = 0, 0, false, "", ""
	if isMode(kind) {
		p.pick = pickOf(p.choices, scopeSession)
	}
}

func (m *model) scopeTitle(kind settingKind, value string, typed bool) string {
	name, given := settingOfKind(kind).name, m.reveal(value)
	shown := given
	switch kind {
	case settingModel:
		shown = m.modelName(value)
	case settingEffort:
		shown = effortLabel(value)
	case settingLimit:
		if micro, err := m.cfg.Settings.ParseLimit(value); err == nil {
			if micro == 0 {
				return "No spending limit"
			}
			shown = dollarsPerRun(micro)
		}
	}
	switch {
	case !typed:
		return name + " " + shown
	case shown == given:
		return ""
	}
	return shown
}

func (m *model) scopeKey(stroke string) {
	p := m.panel
	q := p.scope
	p.pick, _ = moved(stroke, p.pick, len(p.choices))
	switch stroke {
	case "esc", "ctrl+c":
		m.scopeBack()
	case "left":
		if !q.alone {
			m.scopeBack()
		}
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
				m.commitFailure(m.inNames(err), "")
				return
			}
			m.panel.problem = m.errorText(m.inNames(err))
			return
		}
		if m.panel != nil {
			m.panelDone()
		}
	}
}

func (p *settingsPanel) behindQuestion(change func()) {
	q := p.scope
	if q == nil {
		change()
		return
	}
	p.swapWith(q)
	p.scope = nil
	change()
	p.scope = q
	p.swapWith(q)
}

func (p *settingsPanel) swapWith(q *scopeQuestion) {
	p.choices, q.choices = q.choices, p.choices
	p.pick, q.pick = q.pick, p.pick
	p.top, q.top = q.top, p.top
	p.text, q.text = q.text, p.text
	p.note, q.note = q.note, p.note
}

func (m *model) scopeBack() {
	p := m.panel
	q := p.scope
	if q.alone {
		m.panel = nil
		return
	}
	p.scope = nil
	p.swapWith(q)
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
	if id == m.session.Info.Model {
		when = alreadyInUse
	}
	if err := m.useModel(id); err != nil {
		return err
	}
	m.sizeAgain = when == alreadyInUse
	untold := ""
	if m.releaseIfLifted() {
		untold = m.holdUntold(agentdomain.WakeAfterSwitch)
	}
	if !save {
		m.commitChoice(when, cell{"model ", asDetail}, cell{m.friendlyModel(id), asValue}, cell{sessionLine(when), asDetail})
		m.tellHeld(untold)
		return nil
	}
	saveModel := m.cfg.SaveModel
	m.saveChoice(when, []cell{{"model ", asDetail}, {m.friendlyModel(id), asValue}}, func(ctx context.Context) error { return saveModel(ctx, id) }).then(func() { m.tellHeld(untold) })
	return nil
}

func (m *model) useModel(id string) error {
	if err := m.takesEffort(id, m.cfg.Effort.Effort()); err != nil {
		return conversation.OwnErrorf("couldn't switch the model: %w; change it with `/effort` first", err)
	}
	if err := m.session.Model.SetModel(m.parent, id); err != nil {
		return fmt.Errorf("couldn't switch the model: %w", err)
	}
	m.session.Info.Model = id
	return nil
}

func (m *model) takesEffort(id, level string) error {
	if problem := conversation.EffortProblem(m.reveal(id), level, m.cfg.EffortLevels(id)); problem != "" {
		return errors.New(problem)
	}
	return nil
}

func (m *model) helperTakesEffort(id, level string) error {
	if id == "" {
		return nil
	}
	return m.takesEffort(id, level)
}

func (m *model) useEffort(level string) error {
	if err := m.takesEffort(m.session.Info.Model, level); err != nil {
		return err
	}
	for _, helper := range []struct{ key, model string }{{exploreModelKey, m.session.ExploreModel}, {builderModelKey, m.session.BuilderModel}} {
		if err := m.helperTakesEffort(helper.model, level); err != nil {
			return fmt.Errorf("%s %w", m.settingName(helper.key), err)
		}
	}
	return m.cfg.Effort.SetEffort(level)
}

func (m *model) applyEffort(level string, save bool) error {
	if m.cfg.Settings == nil {
		return errors.New("the effort can't be changed in this session")
	}
	when := " from the next request"
	if m.run != nil {
		when = fromNextPrompt
	}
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
		m.commitChoice(when, cell{m.reveal(shown), asValue}, cell{sessionLine(when), asDetail})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []cell{{m.reveal(shown), asValue}}, func(ctx context.Context) error { return settings.SaveEffort(ctx, level) })
	return nil
}

func (m *model) commitChoice(when string, parts ...cell) {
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
		m.panel.problem = m.errorText(m.inNames(err))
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
		m.commitDone([]cell{{limitChosen(micro), asValue}, {sessionLine(when), asDetail}})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []cell{{limitChosen(micro), asValue}}, func(ctx context.Context) error { return settings.SaveLimit(ctx, text) })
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

func (m *model) providerWaits() bool {
	return m.providerNext != "" && m.providerNext != m.cfg.Provider
}

func (m *model) providerRow() string {
	switch {
	case m.providerWaits():
		return m.providerLabel(m.providerNext) + ", " + fromNextNew
	case m.wayNext:
		return m.providerLabel(m.cfg.Provider) + ", " + anotherWayNext
	}
	return m.providerInUse()
}

func (m *model) noteProviderInUse() {
	p := m.panel
	if p.note = m.providerWaiting(); p.note != "" {
		return
	}
	p.note = "a new provider takes effect " + fromNextNew
	if p.pick >= 0 && slices.ContainsFunc(p.choices[p.pick].row.Text, func(v screen.Value) bool { return v.Text == m.cfg.Plan.Name }) {
		return
	}
	p.noteNow(m.providerInUse())
}

func (m *model) providerWaiting() string {
	now := nowPrefix + m.providerInUse() + "; "
	switch {
	case m.providerWaits():
		return now + m.providerLabel(m.providerNext) + " " + fromNextNew
	case m.wayNext:
		return now + anotherWayNext
	}
	return ""
}

func (m *model) providerInUse() string {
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
	m.cfg.Models, m.cfg.ReadModels, m.cfg.FindModel = to.Models, to.ReadModels, to.FindModel
	m.cfg.Estimates = to.Estimates
	m.cfg.Settings = to.Settings
	m.cfg.EffortLevels = to.EffortLevels
	m.cfg.Effort = to.Effort
	m.cfg.Attach = to.Attach
	m.cfg.Plan = to.Plan
	m.providerNext, m.wayNext = "", false
	if to.SameService {
		return
	}
	m.cfg.SessionOnly.drop(settingModel)
	m.cfg.SessionOnly.drop(settingEffort)
}

func (m *model) noteSaved(key string) (fileWrong bool) {
	wrong, foreign := m.cfg.Settings.Warnings(key)
	if wrong != nil {
		m.commitWarning(m.errorText(wrong))
	}
	if foreign != nil {
		m.commitWarning(m.errorText(&namedError{text: m.textInNames(foreign.Error()), err: foreign}))
	}
	return wrong != nil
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
	if on := m.session.Web.WebOn(); on != saved {
		return onOff(on) + "; " + onOff(saved) + " " + afterReload
	}
	return onOff(saved)
}

func (m *model) useWeb(on bool) error {
	if m.session.Web == nil {
		return errors.New(m.noWebSearch())
	}
	if err := m.session.Web.SetWeb(on); err != nil {
		return fmt.Errorf("couldn't switch web search: %w", err)
	}
	return nil
}

func (m *model) applyWeb(on bool) error {
	settings := m.cfg.Settings
	save := func(ctx context.Context) error { return settings.SaveWeb(ctx, on) }
	if m.session.Web == nil {
		m.saveChoice("", []cell{{"web search " + onOff(on), asValue}}, save).then(func() { m.commitWarning(m.noWebSearch() + ", so the setting has no effect here") })
		return nil
	}
	when := fromNextPrompt
	if on == m.session.Web.WebOn() {
		when = alreadyInUse
	}
	if err := m.useWeb(on); err != nil {
		return err
	}
	m.saveChoice(when, []cell{{"web search " + onOff(on), asValue}}, save)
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
	defer m.sayUnplaced()
	if !save {
		m.commitChoice(when, cell{"theme " + m.reveal(name), asValue}, cell{sessionLine(when), asDetail})
		return nil
	}
	settings := m.cfg.Settings
	m.saveChoice(when, []cell{{"theme " + m.reveal(name), asValue}}, func(ctx context.Context) error { return settings.SaveTheme(ctx, name) })
	return nil
}

func (p *settingsPanel) leaveKeys() string {
	if p.direct {
		return keysClose
	}
	return keysBack
}

func (m *model) providerListKeys() string {
	p := m.panel
	keys := keysPick
	if p.pick >= 0 && p.choices[p.pick].value != serverRowValue {
		keys += separator + keysNewKey
	}
	if p.pick >= 0 && slices.ContainsFunc(m.cfg.Providers, func(c ProviderChoice) bool { return c.Server && c.Name == p.choices[p.pick].value }) {
		keys += separator + keysRemove
	}
	return keys + separator + p.leaveKeys()
}

func (p *settingsPanel) asksTrust() bool {
	if p.ext != nil {
		return p.kind != settingExtensions
	}
	return p.kind == settingScreenChoice || p.removing != nil || p.screen != nil && p.safety || p.editing && screen.SaysHowFreely(p.key)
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
	if p.server != nil {
		return m.serverLines()
	}
	if p.entry != nil {
		return m.providerKeyLines()
	}
	if p.removing != nil {
		return m.removalLines()
	}
	if m.panel.connect != nil {
		return m.connectLines()
	}
	if !p.editing {
		return m.settingsLines()
	}
	var lines []string
	if p.text {
		keys, note := panelLimitKeys+separator+p.leaveKeys(), p.note
		switch p.kind {
		case settingKey:
			keys, note = p.asks+panelKeyText+separator+p.leaveKeys(), m.fieldNote()
		case settingScreenText:
			keys, note = p.asks, ""
		}
		if note != "" {
			keys = note + separator + keys
		}
		lines = append(lines, titleLines(th, m.width, p.title, keys)...)
		lines = append(lines, p.field.line(th, m.width))
	} else {
		keys := keysPick + separator + p.leaveKeys()
		switch {
		case p.pressing:
			keys = m.shortcutHead()
		case p.scope != nil && p.scope.alone:
			keys = keysPickClose
		case p.scope != nil:
			keys = keysPickBack
		case p.kind == settingSession:
			keys = keysMove + separator + keysFilter + separator + panelSwitchKeys + keysClose
		case p.kind == settingFork:
			keys = panelForkKeys
		case p.listsModels() && !m.modelsFit():
			keys = keysMove + separator + keysFilter + separator + keysChoose + separator + p.leaveKeys()
		case p.kind == settingProvider:
			keys = m.providerListKeys()
		case p.kind == settingScreenChoice:
			keys = keysPickBack
		case len(p.choices) == 0:
			keys = p.leaveKeys()
		}
		title := p.title
		if p.scope != nil {
			title = p.scope.title
		}
		shown := choiceList(th, m.width, p.choices, p.pick)
		shown.cut = p.kind == settingFork
		shown.spelled, shown.facts, shown.factRows, shown.notes = p.screen != nil || p.other != nil, p.facts, p.factRows, m.panelFoot()
		above := th.aboveList()
		head := titleLines(above, m.width, title, keys)
		switch {
		case p.other != nil:
			room := m.choicesRoom(0) - min(len(p.choices)+len(p.factRows), fewestRows)
			head = extensionTitle(above, m.width, room, p.other.command.Extension, p.other.title, p.other.keys())
		case p.scope != nil || !p.find.typed():
		case len(p.choices) == 0:
			what, elsewhere := "session", ""
			if p.listsModels() {
				what, elsewhere = "model", m.otherModels()
			}
			head = m.noMatchLines(title, &p.find.field, what, elsewhere, len(shown.notes)+1)
			if last := len(head) - 1; head[last] == "" {
				head = head[:last]
			}
		case p.listsModels():
			head = filterTitle(above, m.width, title, &p.find.field, p.find.count(len(p.choices))+separator+keysChoose+separator+keysClear)
		default:
			head = filterTitle(above, m.width, title, &p.find.field, panelSwitchKeys+keysClear)
		}
		if p.listsModels() && len(p.choices) > 0 {
			head = m.underProvider(head, shown)
		}
		lines = append(head, m.visibleChoices(shown, len(head))...)
	}
	if p.problem != "" {
		lines = append(lines, problemRows(th, p.problem, m.width)...)
	}
	if p.other != nil {
		return lines[:min(len(lines), max(m.approvalRoom(), 1))]
	}
	return lines
}

func (m *model) panelFoot() []string {
	if m.panel.answer != "" {
		return noteLines(m.th.fixed(), m.width, m.panel.answer)
	}
	if m.panel.note == "" {
		return nil
	}
	return noteLines(m.th, m.width, m.panel.note)
}

func (m *model) visibleChoices(l *list, head int) []string {
	p := m.panel
	l.top, l.past, l.followed = p.top, p.past, p.problem != ""
	shown := l.lines(m.choicesRoom(head))
	p.top, p.past, p.more = l.top, l.past, l.more
	return shown
}

func (m *model) choicesRoom(head int) int {
	room := m.approvalRoom() - head
	if m.panel.problem != "" {
		room -= len(problemRows(m.th, m.panel.problem, m.width))
	}
	return room
}
