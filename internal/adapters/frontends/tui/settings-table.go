package tui

import (
	"cmp"
	"errors"
	"slices"
	"strings"
)

const (
	headingModel     = "Model and provider"
	headingWorking   = "Working"
	headingLimits    = "Limits"
	headingCommands  = "Running commands"
	headingReading   = "Reading files"
	headingContext   = "Context and sessions"
	headingScreen    = "Screen"
	headingTelemetry = "Updates and telemetry"
)

type setting struct {
	key      string
	heading  string
	name     string
	about    string
	kind     settingKind
	unit     settingUnit
	empty    string
	zero     string
	reserved bool
}

const currentProvider = "provider.*."

var errUnknownSetting = errors.New("a setting of a kind Zest doesn't know; this is a bug in Zest")

var settingsTable = []setting{
	{key: "provider.*.base_url", heading: headingModel, name: "API address", about: "Where Zest reaches the provider's API"},
	{key: "provider.*.key_source", heading: headingModel, name: "API key source", about: "Where the key comes from: file, variable or keychain", empty: "key file, else variable"},
	{key: "provider.*.api_key_env", heading: headingModel, name: "API key variable", about: "The environment variable that can hold the API key"},
	{key: "provider.*.effort", heading: headingModel, name: "Effort", about: "How much work the model puts into each answer", kind: settingEffort, reserved: true},
	{key: exploreModelKey, heading: headingModel, name: "Explore model", about: "The model of the helpers that search the project", empty: "the session's model"},
	{key: "model.max_output_tokens", heading: headingModel, name: "Longest answer", about: "The most the model may write in one answer", unit: unitTokens},
	{key: modelKey, heading: headingModel, name: "Model", about: "The model Zest uses for this session and new ones", kind: settingModel, reserved: true},
	{key: providerNameKey, heading: headingModel, name: "Provider", about: "Whose models Zest uses", kind: settingProvider},
	{key: "provider.*.max_retries", heading: headingModel, name: "Retries", about: "How often Zest sends a failed request again", unit: unitNumber, zero: "none"},

	{key: autopilotKey, heading: headingWorking, name: "Autopilot", about: "Run most commands and edits without asking", kind: settingAutopilot, reserved: true},
	{key: builderKey, heading: headingWorking, name: "Builder", about: "The model plans and reviews; a builder makes the changes", kind: settingBuilder},
	{key: readOnlyKey, heading: headingWorking, name: "Read-only", about: "Run no command and change none of your files", kind: settingReadOnly, reserved: true},
	{key: webKey, heading: headingWorking, name: "Web search", about: "Let the model search the web and read pages", kind: settingWeb},

	{key: "agent.max_turns", heading: headingLimits, name: "Replies per run", about: "Stop a run after this many replies of the model", unit: unitNumber, zero: noLimit},
	{key: runCostKey, heading: headingLimits, name: "Spending limit", about: "Stop a run that has cost this many US dollars", kind: settingLimit, unit: unitDollars},
	{key: "agent.max_tool_calls", heading: headingLimits, name: "Tool calls per run", about: "Stop a run after this many tool calls", unit: unitNumber, zero: noLimit},

	{key: "shell.max_output_bytes", heading: headingCommands, name: "Command output limit", about: "How much of a command's output the model sees", unit: unitBytes},
	{key: "shell.timeout_seconds", heading: headingCommands, name: "Command timeout", about: "Stop a command that runs longer than this", unit: unitSeconds},
	{key: "isolate.image", heading: headingCommands, name: "Container image", about: "The image commands run in when they run in a container"},
	{key: "shell.watch_notice_seconds", heading: headingCommands, name: "Quiet shell notice", about: "Tell the model when a watched shell is silent this long", unit: unitSeconds},
	{key: "shell.watch_repeat_seconds", heading: headingCommands, name: "Quiet shell reminder", about: "Tell it again each time the shell stays silent this long", unit: unitSeconds},
	{key: "shell.runner", heading: headingCommands, name: "Run commands in", about: "This computer (local), or a container, which never asks"},
	{key: "shell.executable", heading: headingCommands, name: "Shell", about: "The bash that runs the model's commands"},

	{key: "read.max_line_chars", heading: headingReading, name: "Characters per line", about: "Where a long line is cut when the model reads a file", unit: unitNumber},
	{key: "read.max_lines", heading: headingReading, name: "Lines per read", about: "The most lines the model gets from one read of a file", unit: unitNumber},

	{key: "context.compaction", heading: headingContext, name: "Automatic compaction", about: "Summarize a long conversation before the window is full"},
	{key: "context.compact_at_tokens", heading: headingContext, name: "Compact at", about: "The size at which automatic compaction starts", unit: unitTokens},
	{key: "sessions.retention_days", heading: headingContext, name: "Keep sessions for", about: "Delete saved sessions that are older than this", unit: unitDays, empty: "until you delete them"},

	{key: "ui.highlight_code", heading: headingScreen, name: "Code colors", about: "Color keywords, strings and comments in the model's code"},
	{key: commandsKey, heading: headingScreen, name: "Command list key", about: "The shortcut that opens the list of commands", empty: notSet},
	{key: "ui.context_usage", heading: headingScreen, name: "Context meter", about: "When the status line shows how full the context window is"},
	{key: "ui.notify", heading: headingScreen, name: "Notifications", about: "How Zest tells you that it waits for you or is done", kind: settingNotify},
	{key: "ui.paste_chip_chars", heading: headingScreen, name: "Paste chip characters", about: "Show a paste longer than this as one short label", unit: unitNumber},
	{key: "ui.paste_chip_lines", heading: headingScreen, name: "Paste chip lines", about: "Show a paste of more lines than this as one short label", unit: unitNumber},
	{key: promptHistoryKey, heading: headingScreen, name: "Prompt history", about: "How many earlier prompts Up brings back", unit: unitNumber, zero: "off"},
	{key: "ui.resumed_messages", heading: headingScreen, name: "Resumed messages", about: "How many of its last messages a resumed session shows", unit: unitNumber, zero: "none"},
	{key: "ui.settings_scope", heading: headingScreen, name: "Save changes", about: "Ask, keep for this session, or save for new ones"},
	{key: "ui.suggestions", heading: headingScreen, name: "Suggestions", about: "Suggest continue after a run that stopped early"},
	{key: "ui.theme", heading: headingScreen, name: "Theme", about: "The colors Zest draws with", kind: settingTheme, reserved: true},
	{key: "ui.verbosity", heading: headingScreen, name: "Verbosity", about: "How much of each tool call the conversation shows", kind: settingVerbosity, reserved: true},

	{key: "telemetry.endpoint", heading: headingTelemetry, name: "Telemetry address", about: "The OpenTelemetry collector that gets traces and metrics", empty: notSet},
	{key: "telemetry.include_content", heading: headingTelemetry, name: "Telemetry content", about: "Send prompts, answers and tool output with the telemetry"},
	{key: telemetryHeadersKey, heading: headingTelemetry, name: "Telemetry headers", about: "Secret headers sent along; only their names show here", empty: notSet},
	{key: "updates.check", heading: headingTelemetry, name: "Update check", about: "Look for a newer release of Zest"},
}

const (
	telemetryHeadersKey = "telemetry.headers"
	noLimit             = "no limit"
	notSet              = "not set"
)

func (s setting) typed() string {
	return strings.ToLower(strings.ReplaceAll(s.name, " ", "-"))
}

func (s setting) inSentence() string {
	first, rest, spaced := strings.Cut(s.name, " ")
	if first == strings.ToUpper(first) {
		return s.name
	}
	if !spaced {
		return strings.ToLower(first)
	}
	return strings.ToLower(first) + " " + rest
}

func (s setting) keyFor(provider string) string {
	if rest, ok := strings.CutPrefix(s.key, currentProvider); ok {
		return "provider." + provider + "." + rest
	}
	return s.key
}

func (s setting) unsets() bool {
	return s.kind != settingProvider && s.key != telemetryHeadersKey
}

func settingOfKey(key, provider string) (setting, bool) {
	return findSetting(func(s setting) bool { return s.keyFor(provider) == key })
}

func settingOfKind(kind settingKind) setting {
	s, _ := findSetting(func(s setting) bool { return s.kind == kind })
	return s
}

func settingTyped(name string) (setting, bool) {
	return findSetting(func(s setting) bool { return "/"+s.typed() == name })
}

func findSetting(is func(setting) bool) (setting, bool) {
	at := slices.IndexFunc(settingsTable, is)
	if at < 0 {
		return setting{}, false
	}
	return settingsTable[at], true
}

func SettingName(name string) bool {
	_, ok := settingTyped("/" + name)
	return ok
}

type SettingRow struct {
	Name  string
	About string
}

func SettingHelp(key, provider string) (SettingRow, bool) {
	s, ok := settingOfKey(key, provider)
	return SettingRow{Name: s.name, About: s.about}, ok
}

type matchRank int

const (
	matchName matchRank = iota
	matchStart
	matchWord
	matchInside
	matchNone
)

func (s setting) match(text string) matchRank {
	name, text := s.typed(), strings.ToLower(strings.ReplaceAll(text, " ", "-"))
	switch {
	case name == text:
		return matchName
	case strings.HasPrefix(name, text):
		return matchStart
	case strings.Contains(name, "-"+text):
		return matchWord
	case strings.Contains(name, text) || strings.Contains(s.key, strings.ReplaceAll(text, "-", "_")):
		return matchInside
	}
	return matchNone
}

func suggestedSettings(text string) []setting {
	if text == "" {
		return nil
	}
	found := slices.DeleteFunc(slices.Clone(settingsTable), func(s setting) bool { return s.match(text) > matchWord })
	slices.SortStableFunc(found, func(a, b setting) int {
		return cmp.Or(cmp.Compare(a.match(text), b.match(text)), byName(a.name, b.name))
	})
	return found
}
