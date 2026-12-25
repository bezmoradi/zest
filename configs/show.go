package configs

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Setting struct {
	Key   string
	Value string
	Note  string
}

func (c Config) Settings() []Setting {
	provider := "provider." + c.Provider + "."
	settings := []Setting{
		modelSetting(c),
		{Key: "model.max_output_tokens", Value: strconv.Itoa(c.MaxOutputTokens)},
		exploreModelSetting(c),
		{Key: ProviderNameKey, Value: Quote(c.Provider)},
		keyEnvSetting(provider, c),
		keySourceSetting(provider, c),
		baseURLSetting(provider, c),
		effortSetting(provider, c),
		{Key: provider + providerRetriesKey, Value: strconv.Itoa(c.MaxRetries)},
		limitSetting("agent.max_turns", c.MaxTurns, "off: no limit on model replies per run"),
		limitSetting("agent.max_tool_calls", c.MaxToolCalls, "off: no limit on tool calls per run"),
		costSetting(c),
		{Key: BuilderKey, Value: strconv.FormatBool(c.Builder)},
		{Key: AutopilotKey, Value: strconv.FormatBool(c.Autopilot)},
		{Key: ReadOnlyKey, Value: strconv.FormatBool(c.ReadOnly)},
		{Key: "shell.executable", Value: Quote(c.Shell)},
		{Key: "shell.runner", Value: Quote(c.ShellRunner)},
		{Key: "shell.timeout_seconds", Value: seconds(c.ShellTimeout)},
		{Key: "shell.max_output_bytes", Value: strconv.Itoa(c.MaxOutputBytes)},
		{Key: "shell.watch_notice_seconds", Value: seconds(c.WatchNotice)},
		{Key: "shell.watch_repeat_seconds", Value: seconds(c.WatchRepeat)},
		{Key: "context.compaction", Value: Quote(c.Compaction)},
		{Key: "context.compact_at_tokens", Value: strconv.Itoa(c.CompactAtTokens)},
		retentionSetting(c),
		{Key: "isolate.image", Value: Quote(c.IsolateImage)},
		{Key: "read.max_lines", Value: strconv.Itoa(c.ReadMaxLines)},
		{Key: "read.max_line_chars", Value: strconv.Itoa(c.ReadMaxLineChars)},
		{Key: allowKey, Value: entriesValue(c.User.Allow)},
		{Key: denyKey, Value: entriesValue(c.User.Deny)},
		{Key: askKey, Value: entriesValue(c.User.Ask)},
		{Key: allowMCPKey, Value: quotedArray(permission.MCPToolNames(c.User.AllowMCPTools))},
		{Key: allowExtKey, Value: quotedArray(permission.ExtensionToolNames(c.User.AllowExtensionTools))},
		mcpSetting(c),
		{Key: "updates.check", Value: strconv.FormatBool(c.UpdatesCheck)},
		{Key: "web.enabled", Value: strconv.FormatBool(c.Web)},
		{Key: toolsKey, Value: toolsValue(c)},
		{Key: hooksKey, Value: hooksValue(c)},
		extensionsSetting(c),
		{Key: "ui.theme", Value: Quote(c.Theme)},
		{Key: "ui.notify", Value: Quote(c.Notify)},
		{Key: "ui.settings_scope", Value: Quote(c.SettingsScope)},
		{Key: "ui.verbosity", Value: Quote(c.Verbosity)},
		{Key: "ui.context_usage", Value: Quote(c.ContextUsage)},
		{Key: "ui.suggestions", Value: strconv.FormatBool(c.Suggestions)},
		{Key: "ui.highlight_code", Value: strconv.FormatBool(c.HighlightCode)},
		{Key: "ui.paste_chip_lines", Value: strconv.Itoa(c.PasteChipLines)},
		{Key: "ui.paste_chip_chars", Value: strconv.Itoa(c.PasteChipChars)},
		limitSetting("ui.prompt_history", c.PromptHistory, "off: Up and Down recall no earlier prompts"),
		limitSetting("ui.resumed_messages", c.ResumedMessages, "off: a resumed session shows none of its messages"),
		commandsKeySetting(c),
	}
	settings = append(settings, telemetrySettings(c)...)
	for _, server := range c.MCPServers {
		if len(server.Tools) > 0 {
			settings = append(settings, Setting{Key: "mcp.servers." + server.Name + ".tools", Value: quotedArray(server.Tools)})
		}
	}
	return settings
}

func modelSetting(c Config) Setting {
	if c.Model == "" {
		return Setting{Key: "model.id", Note: "unset: " + c.Provider + " has no default model"}
	}
	return Setting{Key: "model.id", Value: Quote(c.Model)}
}

func exploreModelSetting(c Config) Setting {
	if c.ExploreModel == "" {
		return Setting{Key: "explore.model", Note: "unset: the session's model"}
	}
	return Setting{Key: "explore.model", Value: Quote(c.ExploreModel)}
}

func commandsKeySetting(c Config) Setting {
	if c.CommandsKey == "" {
		return Setting{Key: commandsKey, Note: "unset: no shortcut opens the list of commands"}
	}
	return Setting{Key: commandsKey, Value: Quote(c.CommandsKey)}
}

func keyEnvSetting(provider string, c Config) Setting {
	if c.APIKeyEnv == "" {
		return Setting{Key: provider + "api_key_env", Note: noKeyNote(c)}
	}
	return Setting{Key: provider + "api_key_env", Value: Quote(c.APIKeyEnv)}
}

func noKeyNote(c Config) string { return "unset: " + c.Provider + " needs no API key" }

func keySourceSetting(provider string, c Config) Setting {
	if c.APIKeyEnv == "" {
		return Setting{Key: provider + "key_source", Note: noKeyNote(c)}
	}
	if c.KeySource == "" {
		return Setting{Key: provider + "key_source", Note: "unset: the key file if it exists, else $" + c.APIKeyEnv}
	}
	return Setting{Key: provider + "key_source", Value: Quote(c.KeySource)}
}

func baseURLSetting(provider string, c Config) Setting {
	s := Setting{Key: provider + "base_url", Value: Quote(c.BaseURL)}
	if c.BaseURLFrom != "" {
		s.Note = "from " + c.BaseURLFrom + ", not the default"
	}
	return s
}

func effortSetting(provider string, c Config) Setting {
	if c.Effort == "" {
		return Setting{Key: provider + "effort", Note: "unset: the model's own default"}
	}
	return Setting{Key: provider + "effort", Value: Quote(c.Effort)}
}

func limitSetting(key string, n int, off string) Setting {
	s := Setting{Key: key, Value: strconv.Itoa(n)}
	if n == 0 {
		s.Note = off
	}
	return s
}

func seconds(d time.Duration) string {
	return strconv.FormatInt(int64(d/time.Second), 10)
}

func costSetting(c Config) Setting {
	s := Setting{Key: RunCostKey, Value: FormatUSD(c.MaxRunCostMicroUSD)}
	if c.MaxRunCostMicroUSD == 0 {
		s.Note = "off: no spending limit per run"
	}
	return s
}

func retentionSetting(c Config) Setting {
	if c.RetentionDays == 0 {
		return Setting{Key: "sessions.retention_days", Note: "unset: sessions are kept until you delete them"}
	}
	return Setting{Key: "sessions.retention_days", Value: strconv.Itoa(c.RetentionDays)}
}

func entriesValue(list []permission.Entry) string {
	entries := make([]string, len(list))
	for i, e := range list {
		entries[i] = e.String()
	}
	return "[" + strings.Join(entries, ", ") + "]"
}

func quotedArray(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = Quote(item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func mcpSetting(c Config) Setting {
	if len(c.MCPServers) == 0 {
		return Setting{Key: mcpServersKey, Note: "unset: no MCP servers"}
	}
	names := make([]string, len(c.MCPServers))
	for i, server := range c.MCPServers {
		names[i] = server.Name
	}
	return Setting{Key: mcpServersKey, Value: quotedArray(names), Note: "zest mcp list shows each server and its tools"}
}

func extensionsSetting(c Config) Setting {
	if len(c.User.Extensions) == 0 {
		return Setting{Key: extensionsKey, Note: "unset: no extensions"}
	}
	names := make([]string, len(c.User.Extensions))
	for i, e := range c.User.Extensions {
		names[i] = e.Name
	}
	return Setting{Key: extensionsKey, Value: quotedArray(names), Note: "zest extension list shows each one and whether it is on"}
}

func FormatUSD(micro int64) string {
	whole := micro / microUSDPerUSD
	frac := micro % microUSDPerUSD
	if frac == 0 {
		return strconv.FormatInt(whole, 10)
	}
	return strings.TrimRight(fmt.Sprintf("%d.%06d", whole, frac), "0")
}

func Quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
