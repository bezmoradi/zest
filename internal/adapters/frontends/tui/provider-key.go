package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	keyFieldChecks  = "checking"
	keyFieldRefused = "%s refused this key"
	keyFieldMaxText = 4096
	panelKeyHint    = "Paste your %s API key and press Enter · Esc to go back"
	panelKeyBusy    = "Esc to stop"
	panelKeyStores  = "saving"
	panelKeyAsked   = "the run waits for your answer; Esc shows what it asks"
)

var ErrKeyRejected = errors.New("the key was refused")

type ProviderKey struct {
	From    string
	Problem string
	Where   string
	Valid   func(value string) error
	Check   func(ctx context.Context, value string) error
	Save    func(ctx context.Context, value string) error
}

type ProviderSaved struct {
	Key          *ProviderKey
	Connect      bool
	Named        bool
	WayChanged   bool
	Plan         Plan
	Model        string
	ModelDropped bool
	FirstModel   ModelChoice
}

type keyField struct {
	label    string
	key      ProviderKey
	line     lineField
	checking bool
	problem  string
	clean    contracts.Sanitizer
}

type keyCheckedMsg struct {
	field *keyField
	value string
	err   error
}

func newKeyField(label string, key ProviderKey, clean contracts.Sanitizer) *keyField {
	return &keyField{label: clean.Reveal(label), key: key, clean: clean, line: lineField{hidden: true, limit: keyFieldMaxText}}
}

func (f *keyField) edit(change func(line *lineField)) {
	if f.checking {
		return
	}
	change(&f.line)
	if f.problem != "" && f.key.Valid(strings.TrimSpace(f.line.text())) == nil {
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
	if errors.Is(msg.err, ErrKeyRejected) {
		f.problem = fmt.Sprintf(keyFieldRefused, f.label)
		if why, said := strings.CutPrefix(msg.err.Error(), ErrKeyRejected.Error()+": "); said {
			f.problem += ": " + f.clean.Sanitize(why)
		}
		return false
	}
	return true
}

func (f *keyField) fail(err error) {
	f.problem = f.clean.Sanitize(err.Error())
}

func (f *keyField) view(th theme, width int) string {
	if f.checking {
		return th.muted.Render(keyFieldChecks)
	}
	return f.line.view(width, th.plain.Reverse(true))
}

type providerKeyEntry struct {
	*keyField
	provider string
	stop     context.CancelFunc
}

func (m *model) saveProvider(name string) {
	p, settings := m.panel, m.cfg.Settings
	var saved ProviderSaved
	m.saveInPanel(panelSaving, func(ctx context.Context) (err error) {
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
	m.panel.typed = false
	m.panel.entry = &providerKeyEntry{keyField: newKeyField(m.providerLabel(name), key, m.cfg.Sanitizer), provider: name}
	m.panel.entry.problem = m.sanitize(key.Problem)
}

func (m *model) checkProviderKey(value string) tea.Cmd {
	ctx, stop := context.WithCancel(m.parent)
	m.panel.entry.stop = stop
	return m.panel.entry.check(ctx, value)
}

func (m *model) providerKeyKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	e := p.entry
	switch stroke := k.Keystroke(); {
	case (stroke == "esc" || stroke == "ctrl+c") && e.checking:
		e.stop()
		e.keyField = newKeyField(e.label, e.key, m.cfg.Sanitizer)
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
	settings, stored := m.cfg.Settings, false
	var saved ProviderSaved
	m.saveInPanelOr(panelSaving, func(ctx context.Context) (err error) {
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

func (m *model) providerKeySaved(e *providerKeyEntry, saved ProviderSaved, unchecked error) {
	tail := "; " + e.label + " starts with the next /new"
	if e.provider == m.cfg.Provider && !saved.WayChanged {
		tail = "; this session uses " + e.label + " already"
	}
	m.noteProvider(e.provider)
	m.commitDone([]span{{e.label + " key saved", m.th.plain}, {tail + m.modelDropped(e.provider, saved), m.th.muted}})
	if unchecked != nil {
		m.commitWarning("Zest couldn't check the " + e.label + " key: " + m.sanitize(unchecked.Error()))
	}
	m.noteSaved(providerNameKey)
}

func (m *model) providerKeyStored(p *settingsPanel, saved ProviderSaved, err error) {
	e := p.entry
	p.entry, p.connect = nil, nil
	if saved.Named {
		m.noteProvider(e.provider)
	}
	if p.kind == settingProvider {
		m.openSetting(settingOfKind(settingProvider))
		p.pick = pickOf(p.choices, e.provider)
	}
	p.problem = e.label + " key saved, but not the switch to " + e.label + ": " + m.sanitize(err.Error())
}

func (m *model) noteProvider(name string) {
	m.providerNext = name
	if name == m.cfg.Provider {
		m.providerNext = ""
	}
}

func (m *model) providerSaved(name string, saved ProviderSaved) {
	label := m.providerLabel(name)
	m.noteProvider(name)
	if saved.WayChanged && name == m.cfg.Provider {
		m.wayNext = true
		m.commitDone([]span{{"provider " + label + wayWith(saved.Plan), m.th.plain}, {" " + fromNextNew + ", and " + savedForNew + m.modelDropped(name, saved), m.th.muted}})
		m.noteSaved(providerNameKey)
		return
	}
	if name == m.cfg.Provider {
		if m.wayNext && m.next != "" {
			m.next = saved.Model
		}
		if m.next == m.session.Info.Model {
			m.next = ""
		}
		m.wayNext = false
		m.commitInfo([]span{{"provider ", m.th.muted}, {label, m.th.plain}, {savedLine(alreadyInUse), m.th.muted}})
		m.noteSaved(providerNameKey)
		return
	}
	m.commitDone([]span{{"provider " + label + saved.Plan.With(), m.th.plain}, {" " + fromNextNew + ", and " + savedForNew + m.modelDropped(name, saved), m.th.muted}})
	m.noteSaved(providerNameKey)
}

func wayWith(plan Plan) string {
	if plan.Name == "" {
		return " with an API key"
	}
	return plan.With()
}

func (m *model) modelDropped(name string, saved ProviderSaved) string {
	if saved.FirstModel.ID != "" && saved.Plan.Name != "" {
		return "; model.id is now " + m.reveal(saved.FirstModel.ID) + ", a model of the plan; /model changes it"
	}
	if saved.FirstModel.ID != "" {
		return "; model.id is now " + m.reveal(saved.FirstModel.ID) + ", the first installed one; /model changes it. " + m.reveal(saved.FirstModel.About)
	}
	if !saved.ModelDropped {
		return ""
	}
	return "; model.id is removed, so " + m.providerLabel(name) + "'s default model is used"
}

func (m *model) providerKeyLines() []string {
	th, e := m.th, m.panel.entry
	saving := m.panel.stopSaving != nil
	hint, shown := fmt.Sprintf(panelKeyHint, e.label), e.view(th, m.width-2)
	if saving {
		shown = th.muted.Render(panelKeyStores)
	}
	if saving || e.checking {
		hint = panelKeyBusy
	}
	lines := inMargin([]span{{settingOfKind(settingProvider).name, th.strong}, {separator + hint, th.muted}}, m.width)
	lines = append(lines, spans(span{glyphUser + " ", th.accentRegular})+shown)
	if m.runAsks() {
		lines = append(lines, inMargin([]span{{panelKeyAsked, th.warning}}, m.width)...)
	}
	if e.problem != "" {
		lines = append(lines, problemRows(th, e.problem, m.width)...)
	}
	return lines
}

func (m *model) keyFieldOpen() bool {
	return m.panel != nil && (m.panel.entry != nil || m.panel.connect != nil)
}
