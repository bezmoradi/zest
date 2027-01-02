package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	keyFieldChecks  = "checking"
	keyFieldRefused = "%s refused this key"
	panelKeyHint    = "Paste your %s API key and press Enter" + separator + keysBack
	panelKeyNew     = "Paste the new %s API key and press Enter" + separator + keysBack
	panelKeyLooks   = "reading where the key comes from"
	panelKeyStays   = "Zest couldn't check this key, so the old one stays: "
	panelKeyStores  = "saving"
	panelKeyAsked   = "the run waits for your answer; Esc shows what it asks"
)

var ErrKeyRejected = errors.New("the key was refused")

type KeyNotTaken struct{ Err error }

func (e KeyNotTaken) Error() string { return e.Err.Error() }

func (e KeyNotTaken) Unwrap() error { return e.Err }

type ProviderKey struct {
	From    string
	Problem error
	Where   string
	TooLong func(value string) error
	Valid   func(value string) error
	Checks  string
	Check   func(ctx context.Context, value string) error
	Save    func(ctx context.Context, value string) error
}

type KeyChange struct {
	Answer   agentdomain.Notice
	Key      *ProviderKey
	Replaces bool
	Then     string
	WithNew  bool
}

type ProviderSaved struct {
	Key          *ProviderKey
	Connect      bool
	Named        bool
	WayChanged   bool
	Changed      []string
	Waits        []string
	OnlyNew      bool
	Plan         Plan
	Model        string
	ModelDropped bool
	FirstModel   ModelChoice
	ServersModel bool
	Test         *OpenServer
	TestModel    string
}

type keyField struct {
	label    string
	key      ProviderKey
	line     lineField
	checking bool
	tooLong  bool
	problem  string
	clean    outsideText
}

type keyCheckedMsg struct {
	field *keyField
	value string
	err   error
}

func newKeyField(label string, key ProviderKey, clean outsideText) *keyField {
	return &keyField{label: clean.reveal(label), key: key, clean: clean, line: lineField{hidden: true, limit: math.MaxInt}}
}

func (f *keyField) edit(change func(line *lineField)) {
	if f.checking {
		return
	}
	change(&f.line)
	value := strings.TrimSpace(f.line.text())
	wasTooLong, tooLong := f.tooLong, f.key.TooLong(value)
	f.tooLong = tooLong != nil
	switch {
	case f.tooLong:
		f.fail(tooLong)
	case wasTooLong, f.problem != "" && f.key.Valid(value) == nil:
		f.problem = ""
	}
}

func (f *keyField) paste(text string) {
	f.edit(func(line *lineField) { line.insert(text) })
}

func (f *keyField) press(k tea.KeyPressMsg) {
	f.edit(func(line *lineField) { line.key(k) })
}

func (f *keyField) blank() bool {
	return strings.TrimSpace(f.line.text()) == ""
}

func (f *keyField) submit(ctx context.Context) tea.Cmd {
	value := strings.TrimSpace(f.line.text())
	f.line.set("")
	if value == "" {
		f.problem = "paste your API key first"
		return nil
	}
	if err := f.key.Valid(value); err != nil {
		f.fail(err)
		return nil
	}
	return f.check(ctx, value)
}

func (f *keyField) check(ctx context.Context, value string) tea.Cmd {
	f.problem, f.checking = "", true
	check := f.key.Check
	return func() tea.Msg {
		return keyCheckedMsg{field: f, value: value, err: check(ctx, value)}
	}
}

func (f *keyField) passed(msg keyCheckedMsg) bool {
	if msg.field != f || !f.checking {
		return false
	}
	f.checking = false
	if notTaken, ok := errors.AsType[KeyNotTaken](msg.err); ok {
		f.fail(notTaken)
		return false
	}
	if errors.Is(msg.err, ErrKeyRejected) {
		f.problem = fmt.Sprintf(keyFieldRefused, f.label)
		if why, said := strings.CutPrefix(msg.err.Error(), ErrKeyRejected.Error()+": "); said {
			f.problem += ": " + f.clean.sanitize(why)
		}
		return false
	}
	return true
}

func (f *keyField) fail(err error) {
	f.problem = f.clean.errorText(err)
}

func (f *keyField) view(th theme, width int) string {
	if f.checking {
		return th.muted.Render(f.clean.reveal(cmp.Or(f.key.Checks, keyFieldChecks)))
	}
	return f.line.view(th, width)
}

type providerKeyEntry struct {
	*keyField
	title    string
	provider string
	change   *KeyChange
	stop     context.CancelFunc
}

func (m *model) saveProvider(name string) {
	p, settings := m.panel, m.cfg.Settings
	var saved ProviderSaved
	m.saveInPanel(keysSaving, func(ctx context.Context) (err error) {
		saved, err = settings.SaveProvider(ctx, name)
		return err
	}, func() {
		if saved.Key != nil {
			m.askProviderKey(name, *saved.Key)
			return
		}
		if saved.Connect {
			m.chooseConnection(name)
			return
		}
		if saved.Test != nil {
			p.serverStart = m.testModel(saved.Test, saved.TestModel, func() tea.Cmd {
				m.saveProvider(name)
				return nil
			})
			return
		}
		signedIn, connect := p.signedIn, p.connect
		m.panelLeft(p)
		m.countUse(p.use)
		if connect != nil {
			m.sayAccount(connect.way.Service, signedIn)
		}
		m.providerSaved(name, saved)
	})
}

func (m *model) askProviderKey(name string, key ProviderKey) {
	title := settingOfKind(settingProvider).name
	if m.panel.typed {
		title = ""
	}
	m.panel.typed = false
	m.panel.entry = &providerKeyEntry{keyField: newKeyField(m.providerLabel(name), key, m.outside()), title: title, provider: name}
	if key.Problem != nil {
		m.panel.entry.problem = m.errorText(key.Problem)
	}
}

func (m *model) changeProviderKey(name string) {
	p, settings := m.panel, m.cfg.Settings
	var change KeyChange
	m.saveInPanel(panelKeyLooks+separator+keysStop, func(ctx context.Context) (err error) {
		change, err = settings.KeyToChange(ctx, name)
		return err
	}, func() {
		if change.Key == nil {
			p.answer = m.outside().holding(change.Answer.Own, change.Answer.Text)
			return
		}
		m.askProviderKey(name, *change.Key)
		p.entry.change = &change
	})
}

func (m *model) providerKeyKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	e := p.entry
	switch stroke := strokeOf(k); {
	case (stroke == "esc" || stroke == "ctrl+c") && e.checking:
		e.stop()
		e.keyField = newKeyField(e.label, e.key, m.outside())
	case stroke == "esc" || stroke == "ctrl+c":
		p.entry = nil
		if m.runAsks() {
			p.connect = nil
		}
	case stroke == "enter" && !e.checking:
		ctx, stop := context.WithCancel(m.parent)
		e.stop = stop
		check := e.submit(ctx)
		if check == nil {
			stop()
		}
		return check
	default:
		e.press(k)
	}
	return nil
}

func (m *model) onKeyChecked(msg keyCheckedMsg) {
	p := m.panel
	if m.quitting || p == nil || p.entry == nil || p.entry.keyField != msg.field {
		return
	}
	e := p.entry
	e.stop()
	if !e.passed(msg) {
		return
	}
	if e.change != nil {
		m.replaceProviderKey(p, msg)
		return
	}
	settings, stored := m.cfg.Settings, false
	var saved ProviderSaved
	m.saveInPanelOr(keysSaving, func(ctx context.Context) (err error) {
		if err := e.key.Save(ctx, msg.value); err != nil {
			return err
		}
		stored = true
		if saved, err = settings.SaveProvider(ctx, e.provider); err == nil && saved.Key != nil {
			return errors.New("the stored key is gone again")
		}
		return err
	}, func() {
		p.entry = nil
		m.panelLeft(p)
		m.countUse(p.use)
		m.providerKeySaved(e, saved, msg.err)
	}, func(err error) {
		if !stored {
			e.fail(err)
			return
		}
		m.providerKeyStored(p, saved, err)
	})
}

func (m *model) replaceProviderKey(p *settingsPanel, msg keyCheckedMsg) {
	e := p.entry
	if msg.err != nil && e.change.Replaces {
		e.problem = panelKeyStays + m.errorText(msg.err)
		return
	}
	m.saveInPanelOr(keysSaving, func(ctx context.Context) error { return e.key.Save(ctx, msg.value) }, func() {
		m.backToProviders(p)
		row := []cell{{e.label + " key saved", asValue}}
		if e.change.Then != "" {
			row = append(row, cell{"; " + e.change.Then, asDetail})
		}
		m.commitDone(row)
		m.warnUnchecked(e, msg.err)
		if e.change.WithNew {
			m.offerDue(e.label + "'s API key")
		}
	}, e.fail)
}

func (m *model) backToProviders(p *settingsPanel) {
	name := p.entry.provider
	p.entry, p.connect = nil, nil
	m.openSetting(settingOfKind(settingProvider))
	p.pick = pickOf(p.choices, name)
}

func (m *model) warnUnchecked(e *providerKeyEntry, unchecked error) {
	if unchecked != nil {
		m.commitWarning("Zest couldn't check the " + e.label + " key: " + m.errorText(unchecked))
	}
}

func (m *model) providerKeySaved(e *providerKeyEntry, saved ProviderSaved, unchecked error) {
	tail := "; " + e.label + " starts with the next session"
	if e.provider == m.cfg.Provider && !saved.WayChanged {
		tail = "; this session uses " + e.label + " already"
	}
	m.noteProvider(e.provider)
	m.commitDone([]cell{{e.label + " key saved", asValue}, {tail + m.modelDropped(e.provider, saved), asDetail}})
	m.warnUnchecked(e, unchecked)
	m.noteSaved(providerNameKey)
	m.offersProvider(e.provider, saved)
	m.warnWaits(saved)
}

func (m *model) providerKeyStored(p *settingsPanel, saved ProviderSaved, err error) {
	e := p.entry
	if saved.Named {
		m.noteProvider(e.provider)
	}
	if p.kind == settingProvider {
		m.backToProviders(p)
	}
	p.entry, p.connect = nil, nil
	p.problem = e.label + " key saved, but not the switch to " + e.label + ": " + m.errorText(m.inNames(err))
}

func (m *model) noteProvider(name string) {
	m.providerNext = name
	if name == m.cfg.Provider {
		m.providerNext = ""
	}
}

func (m *model) providerSaved(name string, saved ProviderSaved) {
	label := m.providerLabel(name)
	m.offersProvider(name, saved)
	defer m.warnWaits(saved)
	m.noteProvider(name)
	if saved.WayChanged && name == m.cfg.Provider {
		m.wayNext = true
		m.commitDone([]cell{{"provider " + label + m.wayWith(saved), asValue}, {" " + fromNextNew + ", and " + savedForNew + m.modelDropped(name, saved), asDetail}})
		m.noteSaved(providerNameKey)
		return
	}
	if name == m.cfg.Provider {
		m.wayNext = false
		m.commitInfo([]cell{{"provider ", asDetail}, {label, asValue}, {savedLine(alreadyInUse), asDetail}})
		m.noteSaved(providerNameKey)
		return
	}
	m.commitDone([]cell{{"provider " + label + saved.Plan.With(), asValue}, {" " + fromNextNew + ", and " + savedForNew + m.modelDropped(name, saved), asDetail}})
	m.noteSaved(providerNameKey)
}

func (m *model) wayWith(saved ProviderSaved) string {
	switch {
	case len(saved.Changed) > 0:
		return " with the changed " + m.settingNames(saved.Changed)
	case saved.Plan.Name == "":
		return " with an API key"
	}
	return saved.Plan.With()
}

func (m *model) modelDropped(name string, saved ProviderSaved) string {
	if saved.FirstModel.ID != "" {
		return "; the model is now " + m.reveal(saved.FirstModel.ID) + ", a model of the plan; `/model` changes it"
	}
	if !saved.ModelDropped {
		return ""
	}
	if saved.ServersModel {
		return "; the model is now " + m.reveal(saved.Model)
	}
	return "; the model is now " + m.providerLabel(name) + "'s default"
}

func (m *model) providerKeyLines() []string {
	th, e := m.th, m.panel.entry
	saving := m.panel.stopSaving != nil
	hint, shown := fmt.Sprintf(panelKeyHint, e.label), e.view(th, m.width-2)
	if e.change != nil && e.change.Replaces {
		hint = fmt.Sprintf(panelKeyNew, e.label)
	}
	if saving {
		shown = th.muted.Render(panelKeyStores)
	}
	if saving || e.checking {
		hint = keysStop
	}
	lines := titleLines(th, m.width, e.title, hint)
	lines = append(lines, typedLine(th, shown))
	if m.runAsks() {
		lines = append(lines, warningLines(th, m.width, panelKeyAsked)...)
	}
	if e.problem != "" {
		lines = append(lines, problemRows(th, e.problem, m.width)...)
	}
	return lines
}

func (m *model) keyFieldOpen() bool {
	return m.panel != nil && (m.panel.entry != nil || m.panel.connect != nil || m.panel.server != nil)
}
