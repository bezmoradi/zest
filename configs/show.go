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
	provider := providerPrefix + c.Provider + "."
	settings := []Setting{
		modelSetting(c),
		{Key: "model.max_output_tokens", Value: strconv.Itoa(c.MaxOutputTokens)},
		helperModelSetting(Setting{Key: "explore.model"}, c.ExploreModel),
		helperModelSetting(Setting{Key: "builder.model"}, c.BuilderModel),
		{Key: ProviderNameKey, Value: Quote(c.Provider)},
		keyEnvSetting(provider, c),
		keySourceSetting(provider, c),
		baseURLSetting(provider, c),
		effortSetting(provider, c),
		{Key: provider + providerRetriesKey, Value: strconv.Itoa(c.MaxRetries)},
		limitSetting(provider+providerRetryWaitKey, int(c.MaxRetryWait/time.Second), "off: a run ends when the provider asks for a wait"),
		{Key: provider + providerSilenceKey, Value: seconds(c.SilenceTimeout)},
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
		{Key: "instructions.max_bytes", Value: strconv.Itoa(c.InstructionsMaxBytes)},
		{Key: "undo.enabled", Value: strconv.FormatBool(c.Undo)},
		{Key: AskKindsKey, Value: quotedArray(c.User.AskKinds().Names())},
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
		{Key: ItemsKey, Value: itemsValue(c)},
		extensionsSetting(c),
		{Key: "ui.theme", Value: Quote(c.Theme)},
		{Key: "ui.notify", Value: Quote(c.Notify)},
		{Key: "ui.settings_scope", Value: Quote(c.SettingsScope)},
		{Key: "ui.verbosity", Value: Quote(c.Verbosity)},
		{Key: "ui.context_usage", Value: Quote(c.ContextUsage)},
		{Key: "ui.modes_place", Value: Quote(c.ModesPlace)},
		{Key: "ui.suggestions", Value: strconv.FormatBool(c.Suggestions)},
		{Key: "ui.highlight_code", Value: strconv.FormatBool(c.HighlightCode)},
		{Key: "ui.paste_chip_lines", Value: strconv.Itoa(c.PasteChipLines)},
		{Key: "ui.paste_chip_chars", Value: strconv.Itoa(c.PasteChipChars)},
		limitSetting("ui.prompt_history", c.PromptHistory, "off: Up and Down recall no earlier prompts"),
		limitSetting("ui.resumed_messages", c.ResumedMessages, "off: a resumed session shows none of its messages"),
		limitSetting("ui.resumed_lines", c.ResumedLines, "off: a resumed session shows its messages whole"),
		limitSetting("ui.most_used", c.MostUsed, "off: the / list has no most used commands, and Zest counts none"),
		commandsKeySetting(c),
	}
	settings = append(settings, c.keySettings()...)
	settings = append(settings, telemetrySettings(c)...)
	settings = append(settings, c.serverSettings()...)
	for _, server := range c.MCPServers {
		settings = append(settings, Setting{Key: mcpServersKey + "." + server.Name + "." + enabledField, Value: strconv.FormatBool(server.Enabled)})
		if len(server.Headers) > 0 {
			settings = append(settings, Setting{Key: mcpServersKey + "." + server.Name + "." + headersField, Value: headersValue(server.Headers)})
		}
		if len(server.Tools.Only) > 0 {
			settings = append(settings, Setting{Key: mcpServersKey + "." + server.Name + "." + toolsField, Value: quotedArray(server.Tools.Only)})
		}
		if len(server.Tools.Except) > 0 {
			settings = append(settings, Setting{Key: mcpServersKey + "." + server.Name + "." + excludeToolsField, Value: quotedArray(server.Tools.Except)})
		}
	}
	for _, tool := range c.User.Tools {
		settings = append(settings, toolTimeoutSetting(tool))
	}
	return settings
}

func toolTimeoutSetting(t Tool) Setting {
	s := Setting{Key: toolsKey + "." + t.Name + "." + timeoutField, Note: "unset: shell.timeout_seconds"}
	if t.Timeout > 0 {
		s.Value, s.Note = seconds(t.Timeout), ""
	}
	return s
}

func modelSetting(c Config) Setting {
	return Setting{Key: "model.id", Value: Quote(c.Model)}
}

func helperModelSetting(s Setting, model string) Setting {
	if model == "" {
		s.Note = "unset: the session's model"
		return s
	}
	s.Value = Quote(model)
	return s
}

func commandsKeySetting(c Config) Setting {
	if c.CommandsKey == "" {
		return Setting{Key: commandsKey, Note: "unset: no shortcut opens the list of commands"}
	}
	return Setting{Key: commandsKey, Value: Quote(c.CommandsKey)}
}

func keyEnvSetting(provider string, c Config) Setting {
	if c.APIKeyEnv == "" {
		return Setting{Key: provider + "api_key_env", Note: "unset: no variable holds this server's API key"}
	}
	return Setting{Key: provider + "api_key_env", Value: Quote(c.APIKeyEnv)}
}

func keySourceSetting(provider string, c Config) Setting {
	if c.KeySource == "" && c.APIKeyEnv == "" {
		return Setting{Key: provider + "key_source", Note: "unset: the key file if it exists, else no key"}
	}
	if c.KeySource == "" {
		return Setting{Key: provider + "key_source", Note: "unset: the key file if it exists, else $" + c.APIKeyEnv}
	}
	return Setting{Key: provider + "key_source", Value: Quote(c.KeySource)}
}

func baseURLSetting(provider string, c Config) Setting {
	s := Setting{Key: provider + "base_url", Value: Quote(c.BaseURL)}
	if c.BaseURLFrom != "" && !c.Server.Named() {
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
	return Setting{Key: mcpServersKey, Value: quotedArray(names), Note: "`zest mcp list` shows each server and its tools"}
}

func extensionsSetting(c Config) Setting {
	if len(c.User.Extensions) == 0 {
		return Setting{Key: extensionsKey, Note: "unset: no extensions"}
	}
	names := make([]string, len(c.User.Extensions))
	for i, e := range c.User.Extensions {
		names[i] = e.Name
	}
	return Setting{Key: extensionsKey, Value: quotedArray(names), Note: "`zest extension list` shows each one and whether it is on"}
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
