package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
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
	case "/sessions":
		m.sessionsCommand(args)
	case "/resume":
		return m.resumeCommand(args)
	case "/status":
		m.commitStatus()
	case "/model":
		m.modelCommand(args)
	case "/compact":
		return m.compactCommand(args)
	case "/retry":
		return m.retryCommand(args)
	case "/accept-edits":
		m.acceptEditsCommand(args)
	case "/allowlist-defaults":
		return m.allowlistDefaultsCommand(args)
	case "/theme":
		m.themeCommand(args)
	case "/reload":
		m.reloadCommand(args)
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
			row("/sessions", "list this folder's saved sessions", 23),
			row("/resume <id>", "switch to a saved session", 23),
			row("/model <id>", "switch the model from the next request", 23),
			row("/model save", "make this session's model the default for new sessions", 23),
			row("/status", "session, model, tokens and cost", 23),
			row("/compact", "summarize the conversation so far to free context", 23),
			row("/retry", "send the request whose answer was discarded again", 23),
			row("/accept-edits [on|off]", "apply edits inside the project without asking, or ask again", 23),
			row("/allowlist-defaults", "offer ls, pwd and git status --porcelain for the allowlist", 23),
			row("/theme [<name>]", "list the themes, or use one for this session", 23),
			row("/reload", "read config.toml and the theme again", 23),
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
		[]span{label("edits"), value(m.editsLabel())},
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
	case len(args) == 1 && args[0] == "save":
		m.saveModel()
	case len(args) == 1:
		m.switchModel(args[0])
	default:
		m.commitInfo([]span{{"usage: /model <id>, with one model ID, or /model save", m.th.danger}})
	}
}

func (m *model) saveModel() {
	if m.cfg.SaveModel == nil {
		m.commitError("the model can't be saved from this session")
		return
	}
	id := m.session.Info.Model
	path, err := m.cfg.SaveModel(id)
	if err != nil {
		m.commitError("couldn't save the model as the default: " + m.sanitize(err.Error()))
		return
	}
	m.next = ""
	m.commitInfo(
		[]span{{"model ", m.th.muted}, {m.reveal(id), m.th.plain}, {" is now the default for new sessions, and this session already uses it", m.th.muted}},
		[]span{{"saved as model.id in ", m.th.muted}, {m.reveal(path), m.th.plain}},
	)
}

func (m *model) switchModel(id string) {
	if m.session.Model == nil {
		m.commitError("the model can't be switched in this session")
		return
	}
	if err := m.session.Model.SetModel(m.parent, id); err != nil {
		m.commitError("couldn't switch the model: " + m.sanitize(err.Error()) + "; the model stays " + m.reveal(m.session.Info.Model))
		return
	}
	m.session.Info.Model = id
	m.next = ""
	m.chosen = true
	m.commitInfo([]span{{"model ", m.th.muted}, {m.reveal(id), m.th.plain}, {" from the next request", m.th.muted}})
}

func (m *model) editsLabel() string {
	if m.editsOn {
		return "accept"
	}
	return "ask"
}
