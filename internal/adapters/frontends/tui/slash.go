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
	var cmd tea.Cmd
	m.counted("/"+strings.TrimPrefix(fields[0], "/"), func() { cmd = m.runCommand(line, expanded, fields[0], fields[1:]) })
	return cmd
}

func (m *model) runCommand(line, expanded, name string, args []string) tea.Cmd {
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
		m.showHelp()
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
	case "/compact":
		return m.compactCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/retry":
		return m.retryCommand(args)
	case "/undo":
		return m.undoCommand(args)
	case "/fork":
		return m.forkCommand(args)
	case "/agent":
		return m.agentCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/review":
		return m.reviewCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case promptsCommandName:
		m.promptsCommand(expanded)
	case "/allowlist-defaults":
		return m.allowlistDefaultsCommand(args)
	case "/reload":
		m.reloadCommand(args)
		return m.askColors()
	case "/settings":
		m.settingsCommand(args, strings.TrimSpace(strings.TrimPrefix(line, name)))
	case "/export":
		m.exportCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/update":
		return m.updateCommand(args)
	case queueCommandName:
		m.commitUsage(queueUsage)
	default:
		if s, ok := settingTyped(name); ok {
			return m.settingCommand(s, args, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expanded), name)))
		}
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
	key     string
	about   string
	fill    string
	setting *setting
	skill   bool
	agent   bool
	used    bool
}

func (c slashCommand) shown() string {
	if c.setting != nil {
		return "/settings " + settingPathMark + " " + c.setting.name
	}
	return c.name()
}

func (c slashCommand) group() string {
	switch {
	case c.used:
		return "Most used"
	case c.skill:
		return "Skills"
	}
	return "Commands"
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
	{key: "/help", about: "Show this list", fill: "/help"},
	{key: "/new", about: "Start a new session", fill: "/new"},
	{key: "/clear", about: "Clear the screen; the session goes on, and /new starts a new one", fill: "/clear"},
	{key: "/sessions", about: "List this folder's saved sessions", fill: "/sessions"},
	{key: "/resume [<id>]", about: "Switch to a saved session, or pick one from a list", fill: "/resume"},
	{key: "/status", about: "Session, model, tokens and cost", fill: "/status"},
	{key: "/context", about: "How full the context window is, and an estimate of what fills it", fill: "/context"},
	{key: "/skills", about: "The skills this session found, and any problem with them", fill: "/skills"},
	{key: "/hooks", about: "The hooks your config file sets; add or remove one", fill: "/hooks"},
	{key: "/extensions", about: "Add, turn on or off, re-pin, clear or remove Wasm extensions", fill: "/extensions"},
	{key: "/permissions", about: "Why Zest asks; add or remove a rule", fill: "/permissions"},
	{key: "/shells [stop <id>]", about: "The background shells the model started, and stop one", fill: "/shells"},
	{key: "/notes", about: "The notes the model keeps for this session, resent after each compaction", fill: "/notes"},
	{key: "/prompts [add <text>|edit <name>]", about: "Put a prompt you saved into the input; save, change or remove one", fill: promptsCommandName},
	{key: "/queue <message>", about: "During a run, hold a message until the run ends, as Alt+Enter does", fill: "/queue"},
	{key: "/compact [<focus>]", about: "Summarize the conversation so far to free context", fill: "/compact"},
	{key: "/retry", about: "Send the request whose answer was discarded again", fill: "/retry"},
	{key: "/review [<focus>]", about: "One adversarial reviewer tries to break your uncommitted work or branch", fill: "/review"},
	{key: "/agent [<name> <task>]", about: "Run one of your agents in a conversation of its own, or list them", fill: "/agent"},
	{key: "/undo [yes|overwrite]", about: "Show what undoing the last task does; /undo yes undoes it", fill: "/undo"},
	{key: "/fork [<n> [undo|keep]]", about: "Start a new session from an earlier prompt of this one", fill: "/fork"},
	{key: "/export [<file>]", about: "Save the conversation as Markdown, by default in Zest's exports/ folder", fill: "/export"},
	{key: "/allowlist-defaults", about: "Offer ls, pwd and git status --porcelain for the allowlist", fill: "/allowlist-defaults"},
	{key: "/settings", about: "Change any setting, or type its name, as in /model", fill: "/settings"},
	{key: "/update", about: "Install the newest Zest release, if there is a newer one", fill: "/update"},
	{key: "/reload", about: "Read config.toml and the theme again", fill: "/reload"},
	{key: "/exit", about: "Quit, as exit and quit alone do", fill: "/exit"},
	{key: "/quit", about: "Quit, as /exit does", fill: "/quit"},
}

var skillHelp = [2]string{"/<skill>", "Start a skill, such as /zest to ask about Zest itself"}

var listedCommands = func() []slashCommand {
	sorted := slices.Clone(slashCommands)
	slices.SortStableFunc(sorted, func(a, b slashCommand) int { return strings.Compare(a.name(), b.name()) })
	return sorted
}()

const newLineAbout = "New line; Enter after a \\ at the end of a line also adds one"

func (m *model) keyRows() [][2]string {
	rows := keyHelp("Ctrl+J")
	if m.shiftEnter {
		rows = keyHelp("Shift+Enter or Ctrl+J")
	}
	if shortcut := m.cfg.Display.CommandsKey; shortcut != "" {
		slash := slices.IndexFunc(rows, func(row [2]string) bool { return row[0] == "/" })
		rows = slices.Insert(rows, slash+1, [2]string{shortcutShown(shortcut), "List the commands at any time; what you were typing comes back after it"})
	}
	return rows
}

func CommandHelp() [][2]string {
	rows := make([][2]string, 0, len(slashCommands))
	for _, c := range slashCommands {
		rows = append(rows, [2]string{c.key, c.about})
	}
	return append(rows, skillHelp)
}

func KeyHelp() [][2]string {
	return keyHelp("Ctrl+J, or Shift+Enter where the terminal sends it")
}

func keyHelp(newLine string) [][2]string {
	return [][2]string{
		{"Enter", "Send; during a run, steer it: the model reads it at its next step"},
		{"Alt+Enter", "During a run, queue the prompt, as /queue does; Option+Return on a Mac"},
		{newLine, newLineAbout},
		{"Up, Down", "Earlier prompts; Up also takes back a queued prompt"},
		{"/", "List the commands: Up and Down select, Tab completes, Esc closes; a space after one shows what it takes"},
		{"@", "List the project's files: Tab or Enter fills in the path, Esc closes"},
		{"Esc", "Close a list or panel; never stops a run"},
		{"Ctrl+C", "Stop the run, clear the input, or, pressed twice, quit"},
		{"Ctrl+D", "Quit when the input is empty"},
		{"Ctrl+V", "Attach the clipboard's image"},
		{"Ctrl+O", "Show the last tool output in full; Esc closes it"},
		{"Tab", "On an empty input, take the suggested prompt"},
		{"Ctrl+Z", "Suspend; fg in your shell brings Zest back"},
		{"Shift+Tab", "Turn autopilot on or off"},
	}
}

func (m *model) commandKey(c slashCommand) string {
	if c.setting == nil {
		return c.key
	}
	if c.setting.key == telemetryHeadersKey {
		return c.name()
	}
	hint := "<" + unitWords[c.setting.unit] + ">"
	if choices := m.typedChoices(*c.setting); len(choices) > 0 {
		hint = strings.Join(choices, "|")
	}
	return c.name() + " [" + hint + "]"
}

func (m *model) typedChoices(s setting) []string {
	switch {
	case s.kind == settingModel:
		choices, _ := m.modelChoices()
		return m.choiceValues(choices)
	case s.kind == settingEffort:
		return m.cfg.EffortLevels(m.session.Info.Model)
	case s.kind == settingTheme && m.cfg.Themes != nil:
		return m.themeNames
	}
	return m.choiceValues(m.settingWords(s))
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

func (m *model) settingUsage(kind settingKind, rest string) string {
	return "usage: " + m.commandKey(m.settingItem(settingOfKind(kind))) + rest
}

func (m *model) showHelp() {
	m.showLongReport("Help", func() []report {
		commands := make([]reportRow, 0, len(slashCommands))
		for _, c := range slashCommands {
			commands = append(commands, m.helpRow(c.name(), c.about))
		}
		if !m.cfg.Clean {
			commands = append(commands, m.helpRow(skillHelp[0], skillHelp[1]))
		}
		keys := make([]reportRow, 0, len(m.keyRows()))
		for _, k := range m.keyRows() {
			keys = append(keys, m.helpRow(k[0], k[1]))
		}
		return []report{
			{heading: "Commands", groups: [][]reportRow{commands}, alignTo: keys},
			{heading: "Keys", groups: [][]reportRow{keys}, alignTo: commands},
		}
	})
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
	if m.cfg.Plan.Name != "" {
		return m.cfg.Plan.Name + separator + "usage: " + m.cfg.Plan.Usage
	}
	if m.cfg.CostUnseen {
		cost = m.providerLabel(m.cfg.Provider) + " reports no cost"
	}
	if m.cfg.Settings == nil {
		return cost
	}
	return cost + separator + m.limitAndFile()
}

func (m *model) modelCommand(args []string) tea.Cmd {
	if len(args) != 1 {
		m.commitUsage(m.settingUsage(settingModel, ", with at most one model ID"))
		return nil
	}
	id := args[0]
	choices, _ := m.modelChoices()
	if m.cfg.FindModel != nil && pickOf(choices, id) < 0 {
		return m.findModel(id)
	}
	if m.listed(choices, id, "model") {
		m.chooseModel(id)
	}
	return nil
}

func (m *model) effortCommand(args []string) {
	switch len(args) {
	case 1:
		if !m.listed(m.effortChoices(), args[0], "effort") {
			return
		}
		if err := m.chooseSetting(settingEffort, args[0]); err != nil {
			m.commitFailure(err, "the effort stays "+effortLabel(m.cfg.Effort.Effort()))
		}
	default:
		m.commitUsage(m.settingUsage(settingEffort, ", with at most one effort level"))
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
