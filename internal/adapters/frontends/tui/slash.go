package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const commandColumnCap = 24

var noArgumentCommands = []string{"/clear", "/help", "/exit", "/new", "/quit", "/status"}

const (
	exitWord = "exit"
	quitWord = "quit"
)

func (m *model) slash(line, expanded string) tea.Cmd {
	fields := strings.Fields(line)
	name, args := fields[0], fields[1:]
	if name == "/clear" && len(args) == 0 {
		m.printed = nil
		m.blankAbove = true
		return tea.Batch(clearScreen(), m.setHint(hintSameConversation, false))
	}
	m.commitUser(line)
	if len(args) > 0 && slices.Contains(noArgumentCommands, name) {
		m.commitUsage("usage: " + name + ", with no arguments")
		return nil
	}
	switch name {
	case "/help":
		m.commitHelp()
	case "/exit", "/quit", exitWord, quitWord:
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
	case "/notes":
		m.notesCommand(args)
	case "/shells":
		m.shellsCommand(args)
	case "/hooks":
		m.hooksCommand(args)
	case permissionsCommandName:
		m.permissionsCommand(args)
	case extensionsCommandName:
		return m.extensionsCommand(args)
	case "/model":
		m.modelCommand(args)
	case "/compact":
		return m.compactCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/retry":
		return m.retryCommand(args)
	case "/undo":
		return m.undoCommand(args)
	case "/fork":
		return m.forkCommand(args)
	case "/review":
		return m.reviewCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/autopilot":
		m.autopilotCommand(args)
	case "/read-only":
		return m.readOnlyCommand(args)
	case "/allowlist-defaults":
		return m.allowlistDefaultsCommand(args)
	case "/theme":
		m.themeCommand(args)
		return m.askColors()
	case "/reload":
		m.reloadCommand(args)
		return m.askColors()
	case "/effort":
		m.effortCommand(args)
	case "/verbosity":
		m.verbosityCommand(args)
	case "/settings":
		m.settingsCommand(args)
	case "/export":
		m.exportCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/update":
		return m.updateCommand(args)
	case queueCommandName:
		m.commitUsage(queueUsage)
	default:
		m.commitRefused(span{"unknown command ", m.th.danger}, span{m.sanitize(name), m.th.strong}, span{"; " + m.wayOnFrom(name), m.th.muted})
	}
	return nil
}

func (m *model) wayOnFrom(unknown string) string {
	var names []string
	for _, c := range m.slashItems() {
		names = append(names, strings.TrimPrefix(c.name(), "/"))
	}
	if near, ok := conversation.Closest(strings.TrimPrefix(unknown, "/"), names); ok {
		return "did you mean /" + near + "?"
	}
	return "/help lists commands"
}

func clearScreen() tea.Cmd {
	return tea.Sequence(tea.Println(clearAll), tea.ClearScreen)
}

type slashCommand struct {
	key   string
	about string
	fill  string
}

func (c slashCommand) tabFill() string {
	if strings.Contains(c.key, " ") {
		return c.fill + " "
	}
	return c.fill
}

func (c slashCommand) name() string {
	return strings.TrimSuffix(c.fill, " ")
}

func (c slashCommand) matches(typed string) bool {
	return strings.HasPrefix(c.name(), typed)
}

var slashCommands = []slashCommand{
	{"/help", "Show this list", "/help"},
	{"/new", "Start a new session", "/new"},
	{"/clear", "Clear the screen; the session goes on, and /new starts a new one", "/clear"},
	{"/sessions", "List this folder's saved sessions", "/sessions"},
	{"/resume [<id>]", "Switch to a saved session, or pick one from a list", "/resume"},
	{"/model [<id>]", "Switch the model for this session or as the default", "/model"},
	{"/effort [<level>]", "Change the effort level for this session or as the default", "/effort"},
	{"/status", "Session, model, tokens and cost", "/status"},
	{"/context", "How full the context window is, and an estimate of what fills it", "/context"},
	{"/skills", "The skills this session found, and any problem with them", "/skills"},
	{"/hooks", "The hooks your config file sets", "/hooks"},
	{"/extensions", "Add, turn on or off, re-pin, clear or remove Wasm extensions", "/extensions"},
	{"/permissions", "Why Zest asks: autopilot, the allow, deny and ask lists, MCP tools", "/permissions"},
	{"/shells [stop <id>]", "The background shells the model started, and stop one", "/shells"},
	{"/notes", "The notes the model keeps for this session, resent after each compaction", "/notes"},
	{"/queue <message>", "During a run, hold a message until the run ends, as Alt+Enter does", "/queue"},
	{"/compact [<focus>]", "Summarize the conversation so far to free context", "/compact"},
	{"/retry", "Send the request whose answer was discarded again", "/retry"},
	{"/review [<focus>]", "One adversarial reviewer tries to break your uncommitted work or branch", "/review"},
	{"/undo [yes|overwrite]", "Show what undoing the last task does; /undo yes undoes it", "/undo"},
	{"/fork [<n> [undo|keep]]", "Start a new session from an earlier prompt of this one", "/fork"},
	{"/export [<file>]", "Save the conversation as Markdown, by default in Zest's exports/ folder", "/export"},
	{"/autopilot [on|off]", "Run most commands and edits without asking, or ask again", "/autopilot"},
	{"/read-only [on|off]", "Offer only the tools that can't change anything, or all again", "/read-only"},
	{"/allowlist-defaults", "Offer ls, pwd and git status --porcelain for the allowlist", "/allowlist-defaults"},
	{"/theme [<name>]", "Switch the theme for this session or as the default", "/theme"},
	{"/verbosity [minimal|normal|verbose]", "How much of each tool call the conversation shows", "/verbosity"},
	{"/settings", "Change the model, effort, spending limit, theme and more", "/settings"},
	{"/update", "Install the newest Zest release, if there is a newer one", "/update"},
	{"/reload", "Read config.toml and the theme again", "/reload"},
	{"/exit", "Quit, as exit and quit alone do", "/exit"},
	{"/quit", "Quit, as /exit does", "/quit"},
}

var listedCommands = func() []slashCommand {
	sorted := slices.Clone(slashCommands)
	slices.SortStableFunc(sorted, func(a, b slashCommand) int { return strings.Compare(a.name(), b.name()) })
	return sorted
}()

const newLineAbout = "New line; Enter after a \\ at the end of a line also adds one"

func (m *model) keyRows() [][2]string {
	if m.shiftEnter {
		return keyHelp("Shift+Enter or Ctrl+J")
	}
	return keyHelp("Ctrl+J")
}

func CommandHelp() [][2]string {
	rows := make([][2]string, 0, len(slashCommands))
	for _, c := range slashCommands {
		rows = append(rows, [2]string{c.key, c.about})
	}
	return rows
}

func KeyHelp() [][2]string {
	return keyHelp("Ctrl+J, or Shift+Enter where the terminal sends it")
}

func keyHelp(newLine string) [][2]string {
	return [][2]string{
		{"Enter", "Send; during a run, steer it: the model reads it at its next step"},
		{"Alt+Enter", "During a run, queue the prompt until the run ends, as /queue does"},
		{newLine, newLineAbout},
		{"Up, Down", "Earlier prompts; Up also takes back a queued prompt"},
		{"/", "List the commands: Up and Down select, Tab completes, Esc closes"},
		{"@", "List the project's files: Tab fills in the path, Esc closes"},
		{"Esc", "Close a list or panel; never stops a run"},
		{"Ctrl+C", "Stop the run, clear the input, or quit"},
		{"Ctrl+D", "Quit when the input is empty"},
		{"Ctrl+V", "Attach the clipboard's image"},
		{"Ctrl+O", "Show the last tool output in full; Esc closes it"},
		{"Tab", "On an empty input, take the suggested prompt"},
		{"Ctrl+Z", "Suspend; fg in your shell brings Zest back"},
		{"Shift+Tab", "Turn autopilot on or off"},
	}
}

func (m *model) commandKey(c slashCommand) string {
	choices := m.commandChoices(c.name())
	if len(choices) == 0 {
		return c.key
	}
	return c.name() + " [" + strings.Join(choices, "|") + "]"
}

func (m *model) commandChoices(name string) []string {
	switch name {
	case "/model":
		choices, _ := m.modelChoices()
		return m.choiceValues(choices)
	case "/effort":
		if m.cfg.Effort == nil {
			return nil
		}
		return m.cfg.EffortLevels
	case "/theme":
		return m.themeNames
	}
	return nil
}

func (m *model) choiceValues(choices []settingChoice) []string {
	values := make([]string, 0, len(choices))
	for _, c := range choices {
		if c.value != "" {
			values = append(values, m.reveal(c.value))
		}
	}
	return values
}

func (m *model) refreshThemeNames() error {
	m.themeNames = nil
	if m.cfg.Themes == nil {
		return nil
	}
	themes, err := m.cfg.Themes.List()
	if err != nil {
		return err
	}
	for _, t := range themes {
		if t.Problem == "" {
			m.themeNames = append(m.themeNames, m.reveal(t.Name))
		}
	}
	slices.SortStableFunc(m.themeNames, byName)
	return nil
}

func (m *model) commandUsage(name, rest string) string {
	for _, c := range slashCommands {
		if c.name() == name {
			return "usage: " + m.commandKey(c) + rest
		}
	}
	return "usage: " + name + rest
}

func wrapChoices(key string, width int) []string {
	width = max(width, 1)
	if cellWidth(key) <= width {
		return []string{key}
	}
	var lines []string
	line := ""
	for piece := range strings.SplitAfterSeq(key, "|") {
		if line != "" && cellWidth(line+piece) > width {
			lines = append(lines, line)
			line = ""
		}
		line += piece
	}
	lines = append(lines, line)
	for i, l := range lines {
		lines[i] = fit(l, width)
	}
	return lines
}

func (m *model) commitHelp() {
	if err := m.refreshThemeNames(); err != nil {
		m.commitFailure(err, "")
	}
	commands := make([]reportRow, 0, len(slashCommands))
	for _, c := range slashCommands {
		commands = append(commands, m.helpRow(m.commandKey(c), c.about))
	}
	keys := make([]reportRow, 0, len(m.keyRows()))
	for _, k := range m.keyRows() {
		keys = append(keys, m.helpRow(k[0], k[1]))
	}
	m.commitReport(
		report{heading: "Commands", groups: [][]reportRow{commands}, keyCap: commandColumnCap},
		report{heading: "Keys", groups: [][]reportRow{keys}, keyCap: commandColumnCap},
	)
}

func (m *model) helpRow(key, about string) reportRow {
	return reportRow{cols: []span{{key, m.th.accentRegular}}, value: []span{{about, m.th.muted}}}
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
		row("Explore", plain(m.exploreModel())),
	}
	closing := ""
	if m.next != "" {
		session = append(session, row("Next model", plain(m.friendlyModel(m.next))))
		closing = "The next model takes effect with /new"
	}
	if fill, ok := m.contextFill(); ok {
		session = append(session, row("Context", plain(fill)))
	}
	if n := m.instructionFiles(); n > 0 {
		session = append(session, row("Instructions", plain(instructionCount(n))))
	}
	tokens := strings.Join([]string{
		conversation.GroupDigits(u.InputTokens) + " uncached in",
		conversation.GroupDigits(u.OutputTokens) + " out",
		conversation.GroupDigits(u.CacheReadTokens) + " cache read",
		conversation.GroupDigits(u.CacheWrite5mTokens+u.CacheWrite1hTokens) + " cache written",
	}, separator)
	usage := []reportRow{
		row("Cost", plain(m.costAndLimit())),
		row("Tokens", plain(tokens)),
	}
	if hits, ok := cacheHits(u); ok {
		usage = append(usage, row("Cache", plain(hits)))
	}
	commands, edits := span{"ask before running", m.th.plain}, span{"ask before applying", m.th.plain}
	if m.autopilotOn {
		commands, edits = span{"run without asking, except the few autopilot still asks for", m.th.warning}, span{"apply without asking, except the few autopilot still asks for", m.th.warning}
	}
	if m.cfg.Permissions().Isolate {
		commands = span{"run without asking, " + isolateOnText, m.th.warning}
	}
	if m.readOnly {
		commands, edits = span{readOnlyCommands, m.th.accent}, span{readOnlyEdits, m.th.accent}
	}
	asking := []reportRow{row("Commands", commands), row("Edits", edits)}
	m.commitReport(report{heading: "Status", groups: [][]reportRow{session, usage, asking}, closing: closing})
}

func cacheHits(u conversation.Usage) (string, bool) {
	read := u.CacheReadTokens
	total := u.InputTokens + read + u.CacheWrite5mTokens + u.CacheWrite1hTokens
	if total == 0 {
		return "", false
	}
	return percent(read, total) + " hit rate", true
}

func (m *model) exploreModel() string {
	if m.session.ExploreModel == "" {
		return "same as the session's model"
	}
	return m.friendlyModel(m.session.ExploreModel)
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
	cost := agentdomain.FormatRoundedDollars(m.usage.CostMicroUSD) + " this session"
	if m.cfg.Settings == nil {
		return cost
	}
	return cost + separator + m.limitAndFile()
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
		if err := m.chooseSetting(settingModel, args[0]); err != nil {
			m.commitFailure(err, "the model stays "+m.reveal(m.session.Info.Model))
		}
	default:
		m.commitUsage(m.commandUsage("/model", ", with at most one model ID"))
	}
}

func (m *model) effortCommand(args []string) {
	if m.cfg.Effort == nil {
		m.commitUsage("/effort isn't available with this provider")
		return
	}
	switch len(args) {
	case 0:
		m.openPicker(settingEffort)
	case 1:
		if !m.listed(m.effortChoices(), args[0], "effort") {
			return
		}
		if err := m.chooseSetting(settingEffort, args[0]); err != nil {
			m.commitFailure(err, "the effort stays "+effortLabel(m.cfg.Effort.Effort()))
		}
	default:
		m.commitUsage(m.commandUsage("/effort", ", with at most one effort level"))
	}
}

func (m *model) instructionFiles() int {
	if m.session.Context == nil {
		return 0
	}
	return len(m.session.Context.InstructionFiles())
}

func instructionCount(n int) string {
	if n == 1 {
		return "1 file sent, listed by /context"
	}
	return strconv.Itoa(n) + " files sent, listed by /context"
}
