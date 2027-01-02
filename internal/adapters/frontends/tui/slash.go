package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

var noArgumentCommands = []string{"/clear", "/diff", "/help", "/exit", "/new", "/status"}

const (
	exitWord = "exit"
	quitWord = "quit"

	mostModelsNamed = 20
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
		return clearScreen()
	}
	m.commitUser(line)
	if len(args) > 0 && slices.Contains(noArgumentCommands, name) {
		m.commitError("usage: `" + name + "`, with no arguments")
		return nil
	}
	switch name {
	case "/help":
		m.showHelp()
	case "/exit", exitWord:
		return m.quit(agentdomain.ExitSuccess)
	case "/new":
		return m.newSession()
	case "/sessions":
		m.sessionsCommand(args)
	case "/status":
		m.showStatus()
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
	case "/diff":
		return m.diffCommand()
	case "/fork":
		return m.forkCommand(args)
	case "/agent":
		return m.agentCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/review":
		return m.reviewCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case promptsCommandName:
		m.promptsCommand(expanded)
	case "/reload":
		return tea.Batch(m.reloadCommand(args), m.askColors())
	case "/settings":
		m.settingsCommand(args, strings.TrimSpace(strings.TrimPrefix(line, name)))
	case "/export":
		m.exportCommand(strings.TrimPrefix(strings.TrimSpace(expanded), name))
	case "/update":
		return m.updateCommand(args)
	default:
		if c, ok := m.otherCommand(name); ok {
			return m.startOtherCommand(c, args)
		}
		if s, ok := settingTyped(name); ok {
			return m.settingCommand(s, args, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expanded), name)))
		}
		m.commitRefused(cell{"unknown command ", asError}, cell{m.sanitize(name), asValue | exact}, cell{"; " + m.wayOnFrom(name), asDetail})
	}
	return nil
}

func (m *model) wayOnFrom(unknown string) string {
	var names []string
	commands := map[string]string{}
	for _, c := range append(m.slashItems(), m.agentItems()...) {
		if _, taken := commands[c.ownName()]; !taken {
			names = append(names, c.ownName())
			commands[c.ownName()] = c.name()
		}
	}
	if near, ok := conversation.Closest(strings.TrimPrefix(unknown, "/"), names); ok {
		return fmt.Sprintf("did you mean `%s`?", commands[near])
	}
	return "`/help` lists commands"
}

func clearScreen() tea.Cmd {
	return tea.Sequence(tea.Println(clearAll), tea.ClearScreen)
}

func (c slashCommand) argument() string {
	return strings.TrimPrefix(strings.TrimPrefix(c.key, c.name()), " ")
}

func (c slashCommand) needsArgument() bool {
	return strings.HasPrefix(c.argument(), "<")
}

func (m *model) withoutArgument() (slashCommand, bool) {
	typed := strings.Join(strings.Fields(m.typedText()), " ")
	for _, c := range slices.Concat(slashCommands, m.agentItems()) {
		if c.needsArgument() && c.name() == typed {
			return c, m.waitsFor(typed) == ""
		}
	}
	return slashCommand{}, false
}

func (m *model) waitsFor(line string) string {
	switch {
	case m.run != nil:
		return m.whyWaits(line, func(d duringRun) string { return d.would })
	case m.builderAtWork():
		return m.whyWaits(line, func(d duringRun) string { return d.beside })
	}
	return ""
}

func (m *model) whyWaits(line string, why func(duringRun) string) string {
	name, argument, _ := strings.Cut(line, " ")
	name = "/" + strings.TrimPrefix(name, "/")
	for _, c := range slashCommands {
		if c.name() != name {
			continue
		}
		if c.during.bare && strings.TrimSpace(argument) == "" {
			return ""
		}
		return why(c.during)
	}
	if s, ok := settingTyped(name); ok && strings.TrimSpace(argument) != "" && slices.Contains(betweenRuns, s.keyFor(m.cfg.Provider)) {
		return changesSettings
	}
	return ""
}

func (m *model) waitsNow(c slashCommand) bool {
	switch {
	case m.run != nil:
		return c.skill || c.agent || c.during.would != "" && !c.during.bare
	case m.builderAtWork():
		return c.agent || c.during.beside != "" && !c.during.bare
	}
	return false
}

func (m *model) askForArgument(c slashCommand) tea.Cmd {
	m.putIn(c)
	return m.setHintUntilTyped("type a " + strings.Trim(c.argument(), "<>") + " first")
}

type slashCommand struct {
	key     string
	about   string
	names   screen.KeyAction
	fill    string
	setting *setting
	skill   bool
	agent   bool
	other   bool
	used    bool
	during  duringRun
}

func (c slashCommand) aboutWith(keys screen.Shortcuts) string {
	if c.names == screen.NoAction {
		return c.about
	}
	return fmt.Sprintf(c.about, keys.Shown(c.names))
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
	case c.other:
		return "Extensions"
	case c.agent:
		return "Agents"
	}
	return "Commands"
}

func (c slashCommand) tabFill() string {
	if strings.Contains(c.key, " ") && !strings.HasSuffix(c.fill, mentionMark) {
		return c.fill + " "
	}
	return c.fill
}

func (c slashCommand) name() string {
	return strings.TrimSuffix(c.fill, " ")
}

func (c slashCommand) matches(typed string) bool {
	return strings.HasPrefix(c.name(), typed) || c.agent && matchByName(c.ownName(), strings.TrimPrefix(typed, "/")) <= matchWord
}

func (c slashCommand) ownName() string {
	if c.agent {
		return strings.TrimPrefix(c.name(), agentPrefix)
	}
	return strings.TrimPrefix(c.name(), "/")
}

const (
	leavesSession   = "would leave its session"
	changesFiles    = "would change files under it"
	startsRun       = "starts a run of its own"
	replacesZest    = "would replace the program it runs in"
	changesSettings = "would change its settings halfway"
	endsSession     = "would end its session"
	showsEnded      = "shows a task once it has ended"
)

const (
	afterRun     = "after this run" + separator
	afterBuilder = "after the builder" + separator
)

type duringRun struct {
	would  string
	beside string
	bare   bool
}

func atOnce() duringRun {
	return duringRun{}
}

func waits(would string) duringRun {
	return duringRun{would: would, beside: would}
}

func startsTurn() duringRun {
	return duringRun{would: startsRun}
}

func readsFiles() duringRun {
	return duringRun{would: startsRun, beside: needsStillFiles}
}

func bareAtOnce(d duringRun) duringRun {
	d.bare = true
	return d
}

var slashCommands = []slashCommand{
	{key: "/help", about: "Show this list", fill: "/help", during: atOnce()},
	{key: "/new", about: "Start a new session", fill: "/new", during: waits(leavesSession)},
	{key: "/clear", about: "Clear the screen; the session goes on, and `/new` starts a new one", fill: "/clear", during: atOnce()},
	{key: "/sessions", about: "Pick a saved session to continue", fill: "/sessions", during: waits(leavesSession)},
	{key: "/status", about: "Session, model, tokens and cost", fill: "/status", during: atOnce()},
	{key: "/context", about: "How full the context window is, and an estimate of what fills it", fill: "/context", during: atOnce()},
	{key: "/skills", about: "Your skills; pick one to start it", fill: "/skills", during: atOnce()},
	{key: "/hooks", about: "The hooks your config file sets; add or remove one", fill: "/hooks", during: atOnce()},
	{key: "/extensions", about: "Add, turn on or off, re-pin, clear or remove Wasm extensions", fill: "/extensions", during: atOnce()},
	{key: "/permissions", about: "Why Zest asks; add or remove a rule", fill: "/permissions", during: atOnce()},
	{key: "/shells [stop <id>]", about: "The background shells the model started, and stop one", fill: "/shells", during: atOnce()},
	{key: "/notes", about: "The notes the model keeps for this session, resent after each compaction", fill: "/notes", during: atOnce()},
	{key: "/prompts [add <text>|edit <name>]", about: "Put a prompt you saved into the input; save, change or remove one", fill: promptsCommandName, during: atOnce()},
	{key: "/queue <message>", about: "During a run, hold a message until the run ends, as %s does", names: screen.QueuePrompt, fill: "/queue", during: atOnce()},
	{key: "/compact [<focus>]", about: "Summarize the conversation so far to free context", fill: "/compact", during: startsTurn()},
	{key: "/retry", about: "Send the request whose answer was discarded again", fill: "/retry", during: startsTurn()},
	{key: "/review [uncommitted | <file> | <focus>]", about: "One adversarial reviewer tries to break your change or a file", fill: "/review", during: readsFiles()},
	{key: "/agent [<name> <task>]", about: "Your agents; pick one and give it a task", fill: "/agent", during: bareAtOnce(readsFiles())},
	{key: "/undo [yes|overwrite]", about: "Show what undoing the last task does; `/undo yes` undoes it", fill: "/undo", during: waits(changesFiles)},
	{key: "/diff", about: "What the last task changed in your files, line by line", fill: "/diff", during: waits(showsEnded)},
	{key: "/fork [<n> [undo|keep]]", about: "Start a new session from an earlier prompt of this one", fill: "/fork", during: waits(leavesSession)},
	{key: "/export [<file>]", about: "Save the conversation as Markdown, by default in Zest's exports/ folder", fill: "/export", during: atOnce()},
	{key: "/settings", about: "Change any setting, or type its name, as in `/model`", fill: "/settings", during: atOnce()},
	{key: "/update", about: "Install the newest Zest release, if there is a newer one", fill: "/update", during: waits(replacesZest)},
	{key: "/reload", about: "Read the config, theme and skills again, for this session", fill: "/reload", during: waits(changesSettings)},
	{key: "/exit", about: "Exit Zest", fill: "/exit", during: waits(endsSession)},
}

const GuideName = "zest"

var guideCommand = slashCommand{key: "/" + GuideName + " [<question>]", about: "Ask how to do something in Zest", fill: "/" + GuideName}

func helpCommands(guide bool) []slashCommand {
	if !guide {
		return listedCommands
	}
	return commandsByName(append(slices.Clip(slashCommands), guideCommand))
}

func (m *model) guideAvailable() bool {
	return slices.ContainsFunc(m.session.Skills.Entries, func(e agentdomain.SkillEntry) bool {
		return e.BuiltIn() && e.Command && e.Name == GuideName
	})
}

var listedCommands = commandsByName(slashCommands)

func commandsByName(commands []slashCommand) []slashCommand {
	return slices.SortedFunc(slices.Values(commands), func(a, b slashCommand) int { return byName(a.name(), b.name()) })
}

const newLineAbout = "New line; Enter after a \\ at the end of a line also adds one"

func (m *model) keyRows() [][2]string {
	display := m.cfg.Display
	newLine := display.Keys.Shown(screen.NewLine)
	if m.shiftEnter {
		newLine = "Shift+Enter or " + newLine
	}
	rows := keyHelp(display.Keys, newLine)
	if display.CommandsKey != "" {
		rows = append(rows, [2]string{screen.ShownKey(display.CommandsKey), "List the commands at any time; what you were typing comes back after it"})
	}
	return keysByName(rows)
}

func keysByName(rows [][2]string) [][2]string {
	return slices.SortedFunc(slices.Values(rows), func(a, b [2]string) int { return byName(a[0], b[0]) })
}

func CommandHelp(keys screen.Shortcuts) [][2]string {
	rows := make([][2]string, 0, len(slashCommands))
	for _, c := range helpCommands(true) {
		rows = append(rows, [2]string{c.key, c.aboutWith(keys)})
	}
	return rows
}

func KeyHelp(keys screen.Shortcuts) [][2]string {
	return keysByName(keyHelp(keys, keys.Shown(screen.NewLine)+", or Shift+Enter where the terminal sends it"))
}

var editingHelp = []struct {
	action screen.KeyAction
	about  string
}{
	{screen.DeleteToLineEnd, "Delete the rest of the line"},
	{screen.DeleteToLineStart, "Delete the line up to the cursor"},
	{screen.DeleteWord, "Delete the word before the cursor"},
}

func keyHelp(keys screen.Shortcuts, newLine string) [][2]string {
	queue := "During a run, queue the prompt, as `/queue` does"
	if !keys.Changed(screen.QueuePrompt) {
		queue += "; Option+Return on a Mac"
	}
	rows := [][2]string{
		{"Enter", "Send; during a run, message the current task: the model reads it at its next step. While the builder works, Enter on the empty input opens its work"},
		{keys.Shown(screen.QueuePrompt), queue},
		{newLine, newLineAbout},
		{"Up, Down", "Earlier prompts; Up also takes back a queued prompt"},
		{"/", "List the commands: Up and Down select, Tab completes, Esc closes; a space after one shows what it takes"},
		{"! <command>", "Run a command in your own shell without a question; the model gets it and its output with your next message"},
		{"!! <command>", "Run one privately: the model never sees it, and Zest doesn't save it"},
		{"@", "List the project's files: Tab or Enter fills in the path, Esc closes"},
		{"Esc", "Close a list or panel; never stops a run"},
		{"Ctrl+C", "Stop the run, clear the input, or, pressed twice, exit. While the builder works, the row above the input says what it stops"},
		{keys.Shown(screen.LeaveZest), "Exit when the input is empty"},
		{keys.Shown(screen.PasteImage), "Attach the clipboard's image"},
		{keys.Shown(screen.OpenOutput), "Show the last tool output in full; Esc closes it"},
		{"Tab", "On an empty input, take the suggested prompt"},
		{keys.Shown(screen.Suspend), "Suspend; `fg` in your shell brings Zest back"},
		{keys.Shown(screen.SwitchAutopilot), "Turn autopilot on or off"},
	}
	for _, e := range editingHelp {
		if keys.Changed(e.action) {
			rows = append(rows, [2]string{keys.Shown(e.action), e.about})
		}
	}
	return rows
}

func (m *model) commandKey(c slashCommand) string {
	if c.setting == nil {
		return c.key
	}
	if !c.setting.takesValue() {
		return c.name()
	}
	hint := "<" + unitWords[c.setting.unit] + ">"
	switch choices := m.typedChoices(*c.setting); {
	case len(choices) > mostModelsNamed && (c.setting.kind == settingModel || isHelperModel(c.setting.key)):
		hint = "<id>"
	case len(choices) > 0:
		hint = strings.Join(choices, "|")
	}
	return c.name() + " [" + hint + "]"
}

func (m *model) typedChoices(s setting) []string {
	switch {
	case s.kind == settingModel:
		return m.choiceValues(m.modelChoices())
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
			values = append(values, m.typable(c.value))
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
			m.themeNames = append(m.themeNames, m.typable(t.Name))
		}
	}
	slices.SortStableFunc(m.themeNames, byName)
	return nil
}

func (m *model) settingUsage(kind settingKind, rest string) string {
	return "usage: " + m.commandKey(m.settingItem(settingOfKind(kind))) + rest
}

func (m *model) showHelp() {
	does := actions{}
	commands := make([]screen.Record, 0, len(slashCommands))
	for _, c := range helpCommands(m.guideAvailable()) {
		row := helpRow(c.name(), c.aboutWith(m.cfg.Display.Keys))
		row.Action = does.named("type", m.entersInput(c))
		commands = append(commands, row)
	}
	keys := make([]screen.Record, 0, len(m.keyRows()))
	for _, k := range m.keyRows() {
		keys = append(keys, helpRow(k[0], k[1]))
	}
	m.showStartable(does, screen.Report{Groups: []screen.ReportGroup{{Title: "Commands", Records: commands}, {Title: "Keys", Records: keys}}})
}

func helpRow(key, about string) screen.Record {
	return screen.Record{Name: key, Text: details(about)}
}

func (m *model) showStatus() {
	info := m.session.Info
	u := m.usage
	rows := map[string]screen.Record{
		screen.StatusSession:  valueRow("Session", m.reveal(info.ID)),
		screen.StatusFolder:   exactRow("Folder", shortPath(m.reveal(info.Root), m.home)),
		screen.StatusProvider: valueRow("Provider", m.providerInUse()),
		screen.StatusModel:    valueRow("Model", m.modelAndEffort(info.Model)),
		screen.StatusExplore:  valueRow("Explore", m.helperModel(m.session.ExploreModel)),
		screen.StatusCost:     valueRow("Cost", m.costAndLimit()),
	}
	if m.session.BuilderModel != "" {
		rows[screen.StatusBuilder] = valueRow("Builder", m.helperModel(m.session.BuilderModel))
	}
	if fill, ok := m.contextFill(); ok {
		rows[screen.StatusContext] = valueRow("Context", fill)
	}
	if n := m.instructionFiles(); n > 0 {
		rows[screen.StatusInstructions] = valueRow("Instructions", instructionCount(n))
	}
	tokens := strings.Join([]string{
		conversation.GroupDigits(u.InputTokens) + " uncached in",
		conversation.GroupDigits(u.OutputTokens) + " out",
		conversation.GroupDigits(u.CacheReadTokens) + " cache read",
		conversation.GroupDigits(u.CacheWrite5mTokens+u.CacheWrite1hTokens) + " cache written",
	}, separator)
	rows[screen.StatusTokens] = valueRow("Tokens", tokens)
	if hits, ok := cacheHits(u); ok {
		rows[screen.StatusCache] = valueRow("Cache", hits)
	}
	commands, edits := value(screen.Plain, "ask before running"), value(screen.Plain, "ask before applying")
	if m.autopilotOn {
		limits := ", except for your ask and deny rules"
		if m.cfg.NoLimits() {
			limits = noLimitsText
		}
		commands, edits = value(screen.Warning, "run without asking"+limits), value(screen.Warning, "apply without asking")
	}
	if m.cfg.Permissions().Isolate {
		commands = value(screen.Warning, "run without asking, "+isolateOnText)
	}
	if m.readOnly {
		commands, edits = value(screen.Active, readOnlyCommands), value(screen.Active, readOnlyEdits)
	}
	asking := []screen.Record{{Name: "Commands", Text: []screen.Value{commands}, Safety: true}, {Name: "Edits", Text: []screen.Value{edits}, Safety: true}}
	m.showReport(screen.Report{Groups: append(m.groupsOf(screen.StatusReport, rows), screen.ReportGroup{Records: asking})})
}

func cacheHits(u conversation.Usage) (string, bool) {
	read := u.CacheReadTokens
	total := u.InputTokens + read + u.CacheWrite5mTokens + u.CacheWrite1hTokens
	if total == 0 {
		return "", false
	}
	return percent(read, total) + " hit rate", true
}

func (m *model) helperModel(id string) string {
	used, followsSession := agentdomain.HelperModel(id, m.session.Info.Model)
	if followsSession {
		return "same as the session's model"
	}
	return m.friendlyModel(used)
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
	cost := cmp.Or(m.spent.Text(agentdomain.FormatRoundedDollars), "unknown") + " this session"
	if m.cfg.Plan.Name != "" {
		return m.cfg.Plan.Name + separator + "usage: " + m.cfg.Plan.Usage
	}
	if m.cfg.Settings == nil {
		return cost
	}
	return cost + separator + m.limitAndFile()
}

func (m *model) modelCommand(typed string) tea.Cmd {
	choices := m.modelChoices()
	id := modelNamed(choices, typed)
	switch {
	case pickOf(choices, id) >= 0:
		return m.chooseModel(id)
	case len(strings.Fields(id)) != 1:
		m.commitError(m.settingUsage(settingModel, ", with at most one model ID"))
		return nil
	}
	return m.findModel(id, m.sessionModel())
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
		m.commitError(m.settingUsage(settingEffort, ", with at most one effort level"))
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
		return "1 file sent, listed by `/context`"
	}
	return strconv.Itoa(n) + " files sent, listed by `/context`"
}
