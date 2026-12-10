package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (m *model) slash(line string) tea.Cmd {
	m.commitUser(line)
	fields := strings.Fields(line)
	name, args := fields[0], fields[1:]
	switch name {
	case "/help":
		m.commitHelp()
	case "/exit":
		return m.quit(agentdomain.ExitSuccess)
	case "/new":
		return m.newSession()
	case "/status":
		m.commitStatus()
	case "/model":
		m.modelCommand(args)
	default:
		word := m.sanitize(name)
		m.commitInfo([]span{{"unknown command ", m.th.danger}, {word, m.th.strong}, {"; /help lists commands", m.th.muted}})
	}
	return nil
}

func (m *model) commitHelp() {
	m.commit(func() string {
		th := m.th
		row := func(key, what string, keyWidth int) string {
			return spans(span{"  ", th.plain}, span{fmt.Sprintf("%-*s", keyWidth, key), th.accent}, span{what, th.muted})
		}
		lines := []string{
			spans(span{"  commands", th.strong}),
			row("/help", "show this list", 23),
			row("/new", "start a new session", 23),
			row("/model <id>", "choose the model for the next /new", 23),
			row("/status", "session, model, tokens and cost", 23),
			row("/exit", "quit", 23),
			spans(span{"  keys", th.strong}),
			row("Enter", "send", 23),
			row("Shift+Enter or Ctrl+J", "new line", 23),
			row("Ctrl+C", "stop the run, clear the input, or quit", 23),
			row("Ctrl+D", "quit when the input is empty", 23),
		}
		for i, l := range lines {
			lines[i] = fit(l, m.width)
		}
		return strings.Join(lines, "\n")
	})
}

func (m *model) commitStatus() {
	info := m.session.Info
	u := m.usage
	mode := "ask"
	if m.cfg.Yes {
		mode = "--yes"
	}
	label := func(name string) span { return span{name + " ", m.th.muted} }
	value := func(v string) span { return span{v, m.th.plain} }
	rows := [][]span{
		{label("session"), value(m.reveal(info.ID))},
		{label("model"), value(m.reveal(info.Model))},
	}
	if m.next != "" {
		rows = append(rows, []span{label("next model"), value(m.reveal(m.next)), {" (takes effect with /new)", m.th.muted}})
	}
	rows = append(rows,
		[]span{label("root"), value(m.reveal(info.Root))},
		[]span{label("input"), value(fmt.Sprintf("%d tok", u.InputTokens))},
		[]span{label("output"), value(fmt.Sprintf("%d tok", u.OutputTokens))},
		[]span{label("cache read"), value(fmt.Sprintf("%d tok", u.CacheReadTokens))},
		[]span{label("cache write"), value(fmt.Sprintf("%d tok", u.CacheWrite5mTokens+u.CacheWrite1hTokens))},
		[]span{label("cost"), value(agentdomain.FormatMicroUSD(u.CostMicroUSD))},
		[]span{label("approval"), value(mode)},
	)
	m.commitInfo(rows...)
}

func (m *model) modelCommand(args []string) {
	switch {
	case len(args) == 0:
		row := []span{{"model ", m.th.muted}, {m.reveal(m.session.Info.Model), m.th.plain}}
		if m.next != "" {
			row = append(row, span{"; next ", m.th.muted}, span{m.reveal(m.next), m.th.plain}, span{" takes effect with /new", m.th.muted})
		}
		m.commitInfo(row)
	case len(args) == 1:
		m.next = args[0]
		m.commitInfo([]span{{"model ", m.th.muted}, {m.reveal(m.next), m.th.plain}, {" takes effect with /new", m.th.muted}})
	default:
		m.commitInfo([]span{{"usage: /model <id>, with one model ID", m.th.danger}})
	}
}

func (m *model) newSession() tea.Cmd {
	model := m.session.Info.Model
	if m.next != "" {
		model = m.next
	}
	m.starting = true
	start := m.start
	return func() tea.Msg {
		session, err := start(model)
		return sessionMsg{session: session, err: err}
	}
}

func (m *model) onSession(msg sessionMsg) tea.Cmd {
	m.starting = false
	if msg.err != nil {
		text := "couldn't start a new session: " + m.sanitize(msg.err.Error())
		m.commit(func() string {
			lines := wrapLines(text, m.width-4)
			return strings.Join(gutter(span{"  " + glyphError + " ", m.th.danger.Bold(true)}, "    ", lines, m.th.danger), "\n")
		})
		return nil
	}
	m.session = msg.session
	m.next = ""
	m.usage = conversation.Usage{}
	m.commitInfo([]span{{"new session ", m.th.muted}, {m.reveal(msg.session.Info.ID), m.th.accent}},
		[]span{{"model ", m.th.muted}, {m.reveal(msg.session.Info.Model), m.th.plain}})
	return nil
}
