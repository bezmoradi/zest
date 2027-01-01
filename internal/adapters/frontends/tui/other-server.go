package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	keepServer   = "No, keep it"
	removeServer = "Yes, remove it"
)

type ServerRemoval struct {
	Refusal string
	Facts   []string
	Remove  func(ctx context.Context) error
}

type serverRemoval struct {
	ServerRemoval
	name string
	pick int
}

type sizeAsked struct {
	session string
	model   string
}

func (m *model) addServer() {
	p := m.panel
	p.typed, p.problem = false, ""
	p.server = newServerForm(m.parent, m.cfg.Settings.ServerSetup(), m.outside())
	p.serverDone = func(form *serverForm) tea.Cmd {
		name := form.open.Name
		m.cfg.Providers = append(m.cfg.Providers, ProviderChoice{Name: name, Label: name, Server: true})
		m.sayTestCost(form)
		m.saveProvider(name)
		return nil
	}
}

func (m *model) sayTestCost(form *serverForm) {
	if form.tested.Cost != "" {
		m.commitNote("the test message cost "+m.reveal(form.tested.Cost), asDetail)
	}
}

func (m *model) testModel(open *OpenServer, id string, done func() tea.Cmd) tea.Cmd {
	if m.panel == nil {
		m.panel = &settingsPanel{direct: true, editing: true, use: m.takeUse()}
	}
	p := m.panel
	var start tea.Cmd
	p.server, start = newModelTest(m.parent, open, id, m.outside())
	p.serverDone = func(form *serverForm) tea.Cmd {
		m.sayTestCost(form)
		return done()
	}
	return start
}

func (m *model) startServerTest() tea.Cmd {
	p := m.panel
	if p == nil || p.server == nil {
		return nil
	}
	start := p.serverStart
	p.serverStart = nil
	return start
}

func (m *model) testedFirst(id string, choose func() tea.Cmd) tea.Cmd {
	if m.cfg.Settings == nil {
		return choose()
	}
	open, err := m.cfg.Settings.ModelToTest(id)
	switch {
	case err != nil:
		m.commitFailure(err, "")
		return nil
	case open == nil:
		return choose()
	}
	alone := m.panel == nil
	return m.testModel(open, id, func() tea.Cmd {
		if alone {
			m.panel = nil
		}
		return choose()
	})
}

func (m *model) askSize() {
	model := m.session.Info.Model
	asked := sizeAsked{session: m.session.Info.ID, model: model}
	if m.cfg.Settings == nil || m.sizeAsked == asked && !m.sizeAgain || !m.ready || m.quitting || m.works() || m.opening != nil || m.panel != nil || m.approval != nil {
		return
	}
	question := m.cfg.Settings.SizeToAsk(model, m.sizeAgain)
	m.sizeAgain = false
	if question == nil {
		return
	}
	m.sizeAsked = asked
	if m.input.Value() != "" {
		m.sizeStays(question)
		return
	}
	m.panel = &settingsPanel{
		direct: true, editing: true, use: m.takeUse(),
		server:     newSizeForm(m.parent, question, model, m.outside()),
		serverDone: func(*serverForm) tea.Cmd { m.panel = nil; return nil },
		serverLeft: func() {
			m.panel = nil
			m.sizeStays(question)
		},
	}
}

func (m *model) sizeStays(question *SizeQuestion) {
	if question.Typed > 0 {
		m.commitNote("the context size stays "+conversation.GroupDigits(question.Typed)+" tokens", asDetail)
		return
	}
	m.commitWarning(question.Unsolved)
}

func (m *model) serverPressed(k tea.KeyPressMsg) tea.Cmd {
	return tea.Batch(m.panel.server.press(k), m.serverSettled())
}

func (m *model) onServerWork(msg serverWorkMsg) tea.Cmd {
	if m.quitting || m.panel == nil || m.panel.server != msg.form {
		return nil
	}
	next := msg.form.take(msg)
	return tea.Batch(next, m.serverSettled())
}

func (m *model) serverSettled() tea.Cmd {
	p := m.panel
	form := p.server
	switch {
	case form.saved:
		p.server = nil
		return p.serverDone(form)
	case form.left:
		p.server = nil
		switch {
		case p.serverLeft != nil:
			p.serverLeft()
		case len(p.choices) == 0 && !p.text:
			m.panel = nil
			m.commitNote("nothing was changed", asDetail)
		}
	}
	return nil
}

func (m *model) serverLines() []string {
	var asked []string
	if m.runAsks() {
		asked = warningLines(m.th, m.width, panelKeyAsked)
	}
	return append(m.panel.server.lines(m.th, m.width, m.approvalRoom()-len(asked)), asked...)
}

func (m *model) askToRemove(name string) {
	p := m.panel
	p.problem = ""
	removal, err := m.cfg.Settings.ServerToRemove(name)
	switch {
	case err != nil:
		p.problem = m.errorText(err)
	case removal.Refusal != "":
		p.answer = m.sanitize(removal.Refusal)
	default:
		p.removing = &serverRemoval{ServerRemoval: removal, name: name}
	}
}

func (m *model) removalKey(k tea.KeyPressMsg) {
	p := m.panel
	r := p.removing
	stroke := strokeOf(k)
	r.pick, _ = moved(stroke, r.pick, 2)
	switch stroke {
	case "esc", "ctrl+c", "left":
		p.removing, p.problem = nil, ""
	case "enter":
		if r.pick == 0 {
			p.removing, p.problem = nil, ""
			return
		}
		m.saveInPanel("removing"+separator+keysStop, r.Remove, func() {
			p.removing = nil
			m.openSetting(settingOfKind(settingProvider))
			m.commitDone([]cell{{"removed the server " + m.reveal(r.name), asValue}})
		})
	}
}

func (m *model) removalLines() []string {
	p := m.panel
	r := p.removing
	keys := keysPickBack
	if p.stopSaving != nil {
		keys = p.note
	}
	head := titleLines(m.th, m.width, "Remove "+m.reveal(r.name)+"?", keys)
	shown := choiceList(m.th, m.width, []settingChoice{choiceOf("", keepServer), choiceOf("", removeServer)}, r.pick)
	for _, fact := range r.Facts {
		shown.notes = append(shown.notes, noteLines(m.th, m.width, m.sanitize(fact))...)
	}
	lines := append(head, m.visibleChoices(shown, len(head))...)
	if p.problem != "" {
		lines = append(lines, problemRows(m.th, p.problem, m.width)...)
	}
	return lines
}
