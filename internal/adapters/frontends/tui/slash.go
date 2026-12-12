package tui

import (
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

func (c slashCommand) matches(typed string) bool {
	return strings.HasPrefix(strings.TrimSuffix(c.fill, " "), typed)
}

var slashCommands = []slashCommand{
	{"/help", "Show this list", "/help"},
	{"/new", "Start a new session", "/new"},
	{"/sessions", "List this folder's saved sessions", "/sessions"},
	{"/resume [<id>]", "Switch to a saved session, or pick one from this folder's", "/resume"},
	{"/model [<id>]", "Switch the model from the next request and make it the default", "/model"},
	{"/effort [<level>]", "Change the effort level from the next request and make it the default", "/effort"},
	{"/status", "Session, model, tokens and cost", "/status"},
	{"/context", "How full the context window is, and an estimate of what fills it", "/context"},
	{"/skills", "The skills this session found, and any problem with them", "/skills"},
	{"/compact [<focus>]", "Summarize the conversation so far to free context", "/compact"},
	{"/retry", "Send the request whose answer was discarded again", "/retry"},
	{"/export [<file>]", "Save the conversation as Markdown, by default in zest-<session>.md", "/export"},
	{"/accept-edits [on|off]", "Apply edits inside the project without asking, or ask again", "/accept-edits"},
	{"/allowlist-defaults", "Offer ls, pwd and git status --porcelain for the allowlist", "/allowlist-defaults"},
	{"/theme [<name>]", "Switch the theme now and make it the default", "/theme"},
	{"/settings", "Change the model, effort, spending limit, theme and accept edits", "/settings"},
	{"/update", "Install the newest Zest release, if there is a newer one", "/update"},
	{"/reload", "Read config.toml and the theme again", "/reload"},
	{"/exit", "Quit", "/exit"},
}

var listedCommands = func() []slashCommand {
	sorted := slices.Clone(slashCommands)
	slices.SortStableFunc(sorted, func(a, b slashCommand) int { return strings.Compare(a.key, b.key) })
	return sorted
}()

var keyRows = [][2]string{
	{"Return/Enter", "Send; during a run, queue the prompt until the run ends"},
	{"Shift+Return/Enter or Ctrl+J", "New line"},
	{"Up, Down", "Earlier prompts; Up also takes back a queued prompt"},
	{"/", "List the commands: Up and Down select, Tab completes, Esc closes"},
	{"Esc", "Stop the run, or close the command list"},
	{"Ctrl+C", "Stop the run, clear the input, or quit"},
	{"Ctrl+D", "Quit when the input is empty"},
}

func (m *model) commitHelp() {
	commands := make([]reportRow, 0, len(slashCommands))
	for _, c := range slashCommands {
		commands = append(commands, m.helpRow(c.key, c.about))
	}
	keys := make([]reportRow, 0, len(keyRows))
	for _, k := range keyRows {
		keys = append(keys, m.helpRow(k[0], k[1]))
	}
	m.commitReport(
		report{heading: "Commands", groups: [][]reportRow{commands}},
		report{heading: "Keys", groups: [][]reportRow{keys}},
	)
}

func (m *model) helpRow(key, about string) reportRow {
	return reportRow{cols: []span{{key, m.th.accent}}, value: []span{{about, m.th.muted}}}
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
	switch len(args) {
	case 0:
		m.openPicker(settingModel)
	case 1:
		choices, _ := m.modelChoices()
		if !m.listed(choices, args[0], "model") {
			return
		}
		if err := m.applyModel(args[0]); err != nil {
			m.commitFailure(err, "the model stays "+m.reveal(m.session.Info.Model))
		}
	default:
		m.commitInfo([]span{{"usage: /model [<id>], with at most one model ID", m.th.danger}})
	}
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
		m.openPicker(settingEffort)
	case 1:
		if !m.listed(m.effortChoices(), args[0], "effort") {
			return
		}
		if err := m.applyEffort(args[0]); err != nil {
			m.commitFailure(err, "the effort stays "+effortLabel(m.cfg.Effort.Effort()))
		}
	default:
		m.commitInfo([]span{{"usage: /effort [<level>], with at most one effort level", m.th.danger}})
	}
}
