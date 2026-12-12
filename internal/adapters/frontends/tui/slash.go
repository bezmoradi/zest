package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (m *model) slash(line, expanded string) tea.Cmd {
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
	case "/context":
		m.contextCommand(args)
	case "/skills":
		m.skillsCommand(args)
	case "/model":
		m.modelCommand(args)
	case "/compact":
		return m.compactCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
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
	case "/effort":
		m.effortCommand(args)
	case "/settings":
		m.settingsCommand(args)
	case "/export":
		m.exportCommand(args)
	case "/update":
		return m.updateCommand(args)
	default:
		word := m.sanitize(name)
		m.commitInfo([]span{{"unknown command ", m.th.danger}, {word, m.th.strong}, {"; /help lists commands", m.th.muted}})
	}
	return nil
}

type slashCommand struct {
	key   string
	about string
	fill  string
}

func (c slashCommand) needsArgument() bool {
	return strings.HasSuffix(c.fill, " ")
}

func (c slashCommand) matches(typed string) bool {
	return strings.HasPrefix(strings.TrimSuffix(c.fill, " "), typed)
}

var slashCommands = []slashCommand{
	{"/help", "show this list", "/help"},
	{"/new", "start a new session", "/new"},
	{"/sessions", "list this folder's saved sessions", "/sessions"},
	{"/resume <id>", "switch to a saved session", "/resume "},
	{"/model <id>", "switch the model from the next request", "/model "},
	{"/model save", "make this session's model the default for new sessions", "/model save"},
	{"/effort [<level>]", "show the effort level, or change it from the next request", "/effort"},
	{"/status", "session, model, tokens and cost", "/status"},
	{"/context", "how full the context window is, and an estimate of what fills it", "/context"},
	{"/skills", "the skills this session found, and any problem with them", "/skills"},
	{"/compact [<focus>]", "summarize the conversation so far to free context", "/compact"},
	{"/retry", "send the request whose answer was discarded again", "/retry"},
	{"/export [<file>]", "save the conversation as Markdown, by default in zest-<session>.md", "/export"},
	{"/accept-edits [on|off]", "apply edits inside the project without asking, or ask again", "/accept-edits"},
	{"/allowlist-defaults", "offer ls, pwd and git status --porcelain for the allowlist", "/allowlist-defaults"},
	{"/theme [<name>]", "list the themes, or use one for this session", "/theme"},
	{"/settings", "change the model, effort, spending limit, theme and accept edits", "/settings"},
	{"/update", "install the newest Zest release, if there is a newer one", "/update"},
	{"/reload", "read config.toml and the theme again", "/reload"},
	{"/exit", "quit", "/exit"},
}

var listedCommands = func() []slashCommand {
	sorted := slices.Clone(slashCommands)
	slices.SortStableFunc(sorted, func(a, b slashCommand) int { return strings.Compare(a.key, b.key) })
	return sorted
}()

var keyRows = [][2]string{
	{"Return/Enter", "send; during a run, queue the prompt until the run ends"},
	{"Shift+Return/Enter or Ctrl+J", "new line"},
	{"Up, Down", "earlier prompts; Up also takes back a queued prompt"},
	{"/", "list the commands: Up and Down select, Tab completes, Esc closes"},
	{"Esc", "stop the run, or close the command list"},
	{"Ctrl+C", "stop the run, clear the input, or quit"},
	{"Ctrl+D", "quit when the input is empty"},
}

const helpKeyWidth = 30

func (m *model) commitHelp() {
	m.commit(func() string {
		th := m.th
		lines := []string{spans(span{"  commands", th.strong})}
		row := func(key, about string) {
			indent := 2 + helpKeyWidth
			for i, part := range wrapLines(about, m.width-indent) {
				lead := span{fmt.Sprintf("  %-*s", helpKeyWidth, key), th.accent}
				if i > 0 {
					lead = span{strings.Repeat(" ", indent), th.plain}
				}
				lines = append(lines, fit(spans(lead, span{part, th.muted}), m.width))
			}
		}
		for _, c := range slashCommands {
			row(c.key, c.about)
		}
		lines = append(lines, spans(span{"  keys", th.strong}))
		for _, k := range keyRows {
			row(k[0], k[1])
		}
		return strings.Join(lines, "\n")
	})
}

func (m *model) commitStatus() {
	info := m.session.Info
	u := m.usage
	row := func(label string, value span) reportRow {
		return reportRow{cols: []span{{label, m.th.muted}}, value: []span{value}}
	}
	plain := func(text string) span { return span{text, m.th.plain} }
	session := []reportRow{
		row("Session", plain(m.reveal(info.ID))),
		row("Folder", plain(shortPath(m.reveal(info.Root), m.home))),
		row("Model", plain(m.modelAndEffort(info.Model))),
	}
	closing := ""
	if m.next != "" {
		session = append(session, row("Next model", plain(m.friendlyModel(m.next))))
		closing = "The next model takes effect with /new"
	}
	if fill, ok := m.contextFill(); ok {
		session = append(session, row("Context", plain(fill)))
	}
	tokens := strings.Join([]string{
		conversation.GroupDigits(u.InputTokens) + " in",
		conversation.GroupDigits(u.OutputTokens) + " out",
		conversation.GroupDigits(u.CacheReadTokens) + " cache read",
		conversation.GroupDigits(u.CacheWrite5mTokens+u.CacheWrite1hTokens) + " cache written",
	}, separator)
	usage := []reportRow{
		row("Cost", plain(m.costAndLimit())),
		row("Tokens", plain(tokens)),
	}
	commands, edits := span{"ask before running", m.th.plain}, span{"ask before applying", m.th.plain}
	switch {
	case m.cfg.Yes:
		commands, edits = span{"run without asking", m.th.warning}, span{"apply without asking", m.th.warning}
	case m.editsOn:
		edits = span{"apply without asking, except protected paths", m.th.warning}
	}
	asking := []reportRow{row("Commands", commands), row("Edits", edits)}
	m.commitReport(report{heading: "Status", groups: [][]reportRow{session, usage, asking}, closing: closing})
}

func (m *model) modelAndEffort(id string) string {
	name := m.friendlyModel(id)
	if m.cfg.Effort == nil {
		return name
	}
	level := m.cfg.Effort.Effort()
	if level == "" {
		return name + separator + "default effort"
	}
	return name + separator + m.reveal(level) + " effort"
}

func (m *model) contextFill() (string, bool) {
	if m.session.Context == nil {
		return "", false
	}
	fill := m.session.Context.ContextFill()
	switch {
	case fill.Used == 0:
		return "not measured yet", true
	case fill.Window == 0:
		return conversation.GroupDigits(fill.Used) + " tokens", true
	}
	return percent(fill.Used, fill.Window) + " of " + conversation.GroupDigits(fill.Window) + " tokens", true
}

func (m *model) costAndLimit() string {
	cost := agentdomain.FormatMicroUSD(m.usage.CostMicroUSD) + " this session"
	if m.cfg.Settings == nil {
		return cost
	}
	return cost + separator + m.readLimit()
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

func (m *model) effortCommand(args []string) {
	if m.cfg.Effort == nil {
		m.commitInfo([]span{{"/effort isn't available with this provider", m.th.danger}})
		return
	}
	switch len(args) {
	case 0:
		level := m.cfg.Effort.Effort()
		if level == "" {
			m.commitInfo([]span{{"effort: the model's default; /effort <level> changes it", m.th.muted}})
			return
		}
		m.commitInfo([]span{{"effort ", m.th.muted}, {m.reveal(level), m.th.plain}, {"; /effort <level> changes it", m.th.muted}})
	case 1:
		if err := m.cfg.Effort.SetEffort(args[0]); err != nil {
			m.commitError("couldn't change the effort: " + m.sanitize(err.Error()))
			return
		}
		m.commitInfo([]span{{"effort ", m.th.muted}, {m.reveal(args[0]), m.th.plain}, {" from the next request; the prompt cache starts over", m.th.muted}})
	default:
		m.commitInfo([]span{{"usage: /effort [<level>], with at most one effort level", m.th.danger}})
	}
}
