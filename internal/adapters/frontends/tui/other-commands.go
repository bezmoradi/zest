package tui

import (
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type otherScreen struct {
	command screen.OtherCommand
	chosen  []string
	shape   screen.ScreenShape
	title   string
	stop    context.CancelFunc
	working bool
}

type otherScreenMsg struct {
	from  *otherScreen
	reply screen.CommandReply
	err   error
}

func (m *model) otherCommand(name string) (screen.OtherCommand, bool) {
	at := slices.IndexFunc(m.commands, func(c screen.OtherCommand) bool { return "/"+c.Name == name })
	if at < 0 {
		return screen.OtherCommand{}, false
	}
	return m.commands[at], true
}

func (m *model) otherCommandItems() []slashCommand {
	items := make([]slashCommand, 0, len(m.commands))
	for _, c := range m.commands {
		items = append(items, slashCommand{key: "/" + c.Name, about: extensionMarked(c.Extension + separator + m.revealLine(c.About)), fill: "/" + c.Name, other: true})
	}
	return items
}

func (m *model) startOtherCommand(c screen.OtherCommand, args []string) tea.Cmd {
	typed := "`/" + c.Name + "`"
	switch {
	case len(args) > 0:
		m.commitError("usage: " + typed + ", with no arguments")
		return nil
	case c.Off != "":
		m.commitError(typed + " is " + agentdomain.CommandOf(c.Extension) + " and can't run: " + m.sanitize(c.Off))
		return nil
	case m.approval != nil:
		m.commitError(typed + " never opens over a question; type it again after your answer")
		return nil
	}
	s := &otherScreen{command: c}
	m.openInPanel(func() {
		m.panel.editing, m.panel.kind, m.panel.other, m.panel.pick = true, settingOther, s, -1
	})
	return m.askOtherScreen(s)
}

func (m *model) askOtherScreen(s *otherScreen) tea.Cmd {
	ctx, stop := context.WithCancel(m.parent)
	s.stop, s.working = stop, true
	q := screen.CommandQuestion{Session: m.session.Info.ID, Root: m.session.Info.Root, ReadOnly: m.readOnly, Command: s.command.Name, Chosen: slices.Clone(s.chosen)}
	drawers := m.cfg.Drawers
	return func() tea.Msg {
		reply, err := drawers.Open(ctx, q)
		return otherScreenMsg{from: s, reply: reply, err: err}
	}
}

func (m *model) onOtherScreen(msg otherScreenMsg) {
	s := msg.from
	s.stop()
	p := m.panel
	if p == nil || p.other != s {
		return
	}
	s.working, m.answered = false, time.Now()
	switch {
	case msg.err != nil:
		p.problem = m.otherProblem(s, msg.err)
		if len(s.chosen) > 0 {
			s.chosen = s.chosen[:len(s.chosen)-1]
		}
	case msg.reply.Screen.Shows():
		m.showOtherScreen(msg.reply.Screen)
	default:
		m.panel = nil
		m.putOtherText(msg.reply.Input)
	}
}

func (m *model) enterCameBefore(k tea.KeyPressMsg) bool {
	if strokeOf(k) != "enter" || m.arrived.Sub(m.answered) >= keyGuard {
		return false
	}
	m.answered = later(m.answered, m.arrived)
	return true
}

func (m *model) otherProblem(s *otherScreen, err error) string {
	text := "the extension " + s.command.Extension + " gave no screen: " + m.errorText(err)
	if _, stopped := errors.AsType[*screen.StoppedError](err); stopped {
		return text + ". `/reload` starts it again"
	}
	return text
}

func (m *model) showOtherScreen(given screen.OtherScreen) {
	p := m.panel
	p.other.shape, p.other.title = given.Shape, m.revealLine(given.Title)
	p.choices, p.factRows, p.pick, p.top, p.past = nil, nil, -1, 0, 0
	for _, r := range given.Rows {
		shown := screen.Record{Name: m.revealLine(r.Name), Values: m.revealValues(r.Values), Text: m.revealValues(r.Text)}
		if given.Chooses() {
			p.choices, p.pick = append(p.choices, settingChoice{value: r.Name, row: shown}), 0
		} else {
			p.factRows = append(p.factRows, shown)
		}
	}
}

func (m *model) putOtherText(text string) {
	m.freeInput()
	m.setInput(m.asMessage(text))
	m.menuClosed, m.at.closed, m.words.closed = m.input.Value(), m.input.Value(), m.input.Value()
}

func (m *model) otherScreenKey(stroke string) tea.Cmd {
	p := m.panel
	s := p.other
	switch {
	case stroke == "esc", stroke == "ctrl+c":
		m.closeOtherScreen()
	case s.working:
	case len(p.choices) == 0:
		if past, scrolled := pastTheRows(stroke, p.past, p.more); scrolled {
			p.past = past
		}
	case stroke == "enter":
		p.problem = ""
		s.chosen = append(s.chosen, p.choices[p.pick].value)
		return m.askOtherScreen(s)
	default:
		p.pick, _ = moved(stroke, p.pick, len(p.choices))
	}
	return nil
}

func (m *model) closeOtherScreen() {
	if m.panel == nil || m.panel.other == nil {
		return
	}
	m.panel.other.stop()
	m.panel, m.answered = nil, time.Time{}
}

func (s *otherScreen) keys() string {
	switch {
	case s.working:
		return keysWorking + separator + keysClose
	case s.shape == screen.ReportScreen:
		return keysScroll + separator + keysClose
	case s.shape == "":
		return keysClose
	}
	return keysPickClose
}
