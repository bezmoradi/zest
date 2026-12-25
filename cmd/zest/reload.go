package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxListedTheme = 200
	themeNameRule  = "its file name isn't a theme name, which is " + configs.ThemeNameShape + ", followed by .json"
	fromNextNew    = "from the next /new"
)

type themeFiles struct {
	dir string
}

var _ tui.Themes = themeFiles{}

func newThemeFiles(paths configs.Paths) themeFiles {
	return themeFiles{dir: paths.Themes()}
}

func (t themeFiles) Folder() string {
	return t.dir
}

func (t themeFiles) Load(name string) (tui.Theme, error) {
	if t, ok := tui.BuiltInTheme(name); ok {
		return t, nil
	}
	if !configs.ValidThemeName(name) {
		return tui.Theme{}, fmt.Errorf("%q isn't a theme name: a name is %s", name, configs.ThemeNameShape)
	}
	return tui.ReadTheme(t.dir, name)
}

func (t themeFiles) List() ([]tui.ThemeInfo, error) {
	var list []tui.ThemeInfo
	for _, name := range tui.BuiltInThemeNames() {
		list = append(list, tui.ThemeInfo{Name: name, BuiltIn: true})
	}
	entries, err := os.ReadDir(t.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return list, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %s", t.dir, pathFailure(err))
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), tui.ThemeFileSuffix)
		if _, builtIn := tui.BuiltInTheme(name); !ok || builtIn || strings.HasPrefix(name, ".") {
			continue
		}
		if len(list) > maxListedTheme {
			break
		}
		info := tui.ThemeInfo{Name: name}
		if !configs.ValidThemeName(name) {
			info.Problem = themeNameRule
			list = append(list, info)
			continue
		}
		theme, err := tui.ReadTheme(t.dir, name)
		if fe, isFile := errors.AsType[*tui.FileError](err); isFile {
			info.Problem = fe.Problem
		} else if err != nil {
			info.Problem = err.Error()
		}
		info.Appearance = theme.Appearance()
		list = append(list, info)
	}
	return list, nil
}

func loadTheme(themes themeFiles, name string) (tui.Theme, error) {
	theme, err := themes.Load(name)
	if err != nil {
		return tui.Theme{}, fmt.Errorf("ui.theme: %w", err)
	}
	return theme, nil
}

func themeAtStart(cfg configs.Config) (tui.Theme, error) {
	theme, err := loadTheme(newThemeFiles(cfg.Paths), cfg.Theme)
	if err != nil {
		return tui.Theme{}, fmt.Errorf("%w; zest config set %s default goes back to the default theme", err, themeKey)
	}
	return theme, nil
}

type reloadTiming int

const (
	fromNextRequest reloadTiming = iota
	fromNextSession
	afterRestart
)

type reloadKey struct {
	key  string
	when reloadTiming
}

const providerKeyPrefix = "provider.<name>."

var reloadKeys = map[string]reloadKey{
	"MaxOutputTokens":    {"model.max_output_tokens", fromNextRequest},
	"MaxTurns":           {"agent.max_turns", fromNextRequest},
	"MaxToolCalls":       {"agent.max_tool_calls", fromNextRequest},
	"MaxRunCostMicroUSD": {configs.RunCostKey, fromNextRequest},
	"Shell":              {"shell.executable", fromNextSession},
	"ShellTimeout":       {"shell.timeout_seconds", fromNextSession},
	"MaxOutputBytes":     {"shell.max_output_bytes", fromNextSession},
	"Provider":           {configs.ProviderNameKey, afterRestart},
	"APIKeyEnv":          {providerKeyPrefix + "api_key_env", afterRestart},
	"BaseURL":            {providerKeyPrefix + "base_url", afterRestart},
	"CompactAtTokens":    {"context.compact_at_tokens", afterRestart},
	"RetentionDays":      {"sessions.retention_days", afterRestart},
	"KeySource":          {providerKeyPrefix + "key_source", afterRestart},
	"BaseURLFrom":        {providerKeyPrefix + "base_url", afterRestart},
	"Effort":             {providerKeyPrefix + "effort", afterRestart},
	"ShellRunner":        {"shell.runner", afterRestart},
	"Compaction":         {"context.compaction", afterRestart},
	"IsolateImage":       {"isolate.image", afterRestart},
	"UpdatesCheck":       {"updates.check", afterRestart},
	"Web":                {"web.enabled", afterRestart},
	"Builder":            {"agent.builder", afterRestart},
	"Autopilot":          {"agent.autopilot", afterRestart},
	"ReadOnly":           {"agent.read_only", afterRestart},
	"MCPServers":         {"mcp.servers", afterRestart},
	"MaxRetries":         {providerKeyPrefix + "max_retries", afterRestart},
	"PromptHistory":      {"ui.prompt_history", afterRestart},
	"ExploreModel":       {"explore.model", afterRestart},
	"ReadMaxLines":       {"read.max_lines", fromNextSession},
	"ReadMaxLineChars":   {"read.max_line_chars", fromNextSession},
	"WatchNotice":        {"shell.watch_notice_seconds", fromNextSession},
	"WatchRepeat":        {"shell.watch_repeat_seconds", fromNextSession},
}

var namedApart = map[string]bool{"OtherKeyEnvs": true, "ProviderKeySources": true, "Telemetry": true}

var reloadedApart = map[string]bool{"Model": true, "Theme": true, "Notify": true, "SettingsScope": true, "Verbosity": true, "User": true, "Paths": true, "ContextUsage": true, "Suggestions": true, "HighlightCode": true, "PasteChipLines": true, "PasteChipChars": true, "ResumedMessages": true, "CommandsKey": true}

func displayOf(cfg configs.Config) tui.Display {
	return tui.Display{
		ContextUsage:    cfg.ContextUsage,
		Suggestions:     cfg.Suggestions,
		HighlightCode:   cfg.HighlightCode,
		PasteChipLines:  cfg.PasteChipLines,
		PasteChipChars:  cfg.PasteChipChars,
		ResumedMessages: cfg.ResumedMessages,
		CommandsKey:     cfg.CommandsKey,
	}
}

type reloader struct {
	sessions   *uiSessions
	allowlist  *userConfig
	themes     themeFiles
	configFile string
	flagModel  string
	fileModel  string
	flagEffort string
	clean      bool
}

func (r *reloader) reload() (tui.Reloaded, error) {
	fresh, err := loadConfig(r.configFile)
	if err != nil {
		if userErr, ok := errors.AsType[*configs.UserConfigError](err); ok {
			return tui.Reloaded{}, &tui.FileError{What: "config", Path: userErr.Path, Problem: userErr.Problem}
		}
		return tui.Reloaded{}, err
	}
	if r.clean {
		fresh = cleanConfig(fresh)
	}
	if err := checkModelSettings(fresh); err != nil {
		return tui.Reloaded{}, &tui.FileError{What: "config", Path: fresh.Paths.UserConfig(), Problem: err.Error()}
	}
	theme, err := r.themes.Load(fresh.Theme)
	if err != nil {
		return tui.Reloaded{}, err
	}
	s := r.sessions
	s.mu.Lock()
	old, tables, active, root := s.cfg, maps.Clone(s.providerTables), s.extensions.active, s.root
	s.mu.Unlock()
	if r.flagEffort != "" && old.Effort == r.flagEffort {
		fresh.Effort = r.flagEffort
	}
	if fresh.Shell != old.Shell {
		if err := locateShell(fresh.Shell, root); err != nil {
			return tui.Reloaded{}, &tui.FileError{What: "config", Path: fresh.Paths.UserConfig(), Problem: err.Error()}
		}
	}
	next, out, err := reloadedConfig(old, fresh)
	if err != nil {
		return tui.Reloaded{}, err
	}
	out.Provider = fresh.Provider
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		if name == old.Provider && name == fresh.Provider {
			continue
		}
		keys, err := changedProviderKeys(name, tables[name], fresh.User.Providers[name])
		if err != nil {
			return tui.Reloaded{}, err
		}
		if name == fresh.Provider {
			out.NextSession = append(out.NextSession, keys...)
		} else {
			out.OnSwitch = append(out.OnSwitch, keys...)
		}
	}
	extensions := extensionsChanged(old.User, fresh.User)
	restartExtensions := !reflect.DeepEqual(old.User.Extensions, fresh.User.Extensions) || slices.ContainsFunc(active, func(e agentdomain.ActiveExtension) bool { return e.Unavailable != "" }) || moduleChanged(fresh.User.Extensions)
	if restartExtensions {
		extensions = append(extensions, "extensions")
	}
	listsChanged, err := r.reloadAllowlist(fresh.User)
	if err != nil {
		return tui.Reloaded{}, err
	}
	s.mu.Lock()
	s.reloadExtensions = s.reloadExtensions || restartExtensions
	s.nextProvider = ""
	if differentWay(old, fresh) {
		s.nextProvider = fresh.Provider
		withProvider := func(key string) bool {
			return key == configs.ProviderNameKey || key == exploreModelKey || strings.HasPrefix(key, "provider."+fresh.Provider+".")
		}
		sooner := slices.DeleteFunc(slices.Clone(out.Restart), func(key string) bool { return !withProvider(key) })
		out.Restart = slices.DeleteFunc(out.Restart, withProvider)
		out.NextSession = append(sooner, out.NextSession...)
	}
	if r.flagModel == "" && fresh.Model != r.fileModel && fresh.Provider == old.Provider {
		next.Model = fresh.Model
		out.Model = fresh.Model
		out.NextSession = append([]string{modelKey}, out.NextSession...)
	}
	r.fileModel = fresh.Model
	s.cfg = next
	if slices.ContainsFunc(out.NextSession, func(key string) bool { return strings.HasPrefix(key, "shell.") }) {
		s.retireShells()
	}
	s.mu.Unlock()
	out.NextSession = append(out.NextSession, extensions...)
	if r.allowlist.replaceDenylist(fresh.User.Denylist()) {
		listsChanged = append(listsChanged, "permissions.deny")
	}
	if r.allowlist.replaceAsklist(fresh.User.Asklist()) {
		listsChanged = append(listsChanged, "permissions.ask")
	}
	out.NextRequest = append(listsChanged, out.NextRequest...)
	out.Theme = theme
	out.Notify = fresh.Notify
	out.Scope = fresh.SettingsScope
	out.Verbosity = fresh.Verbosity
	out.Display = displayOf(fresh)
	out.MaxOutputTokens = next.MaxOutputTokens
	out.Limits = agentdomain.Limits{
		MaxTurns:           next.MaxTurns,
		MaxToolCalls:       next.MaxToolCalls,
		MaxRunCostMicroUSD: next.MaxRunCostMicroUSD,
	}
	return out, nil
}

var savedKeys = map[string]tui.KeyTiming{
	"Autopilot":       tui.KeyNow,
	"ReadOnly":        tui.KeyNow,
	"PromptHistory":   tui.KeyNow,
	"Builder":         tui.KeyNextPrompt,
	"Web":             tui.KeyNextPrompt,
	"Model":           tui.KeyNextRequest,
	"Effort":          tui.KeyNextRequest,
	"ExploreModel":    tui.KeyNextRequest,
	"Compaction":      tui.KeyNextRequest,
	"CompactAtTokens": tui.KeyNextRequest,
	"MaxRetries":      tui.KeyNextRequest,
}

func (r *reloader) useKey(key string) (tui.InUse, error) {
	fresh, err := loadConfig(r.configFile)
	if err != nil {
		return tui.InUse{}, err
	}
	used := tui.InUse{Autopilot: fresh.Autopilot, ReadOnly: fresh.ReadOnly, Builder: fresh.Builder, Web: fresh.Web, Model: fresh.Model, Effort: fresh.Effort, ExploreModel: fresh.ExploreModel, PromptHistory: fresh.PromptHistory}
	s := r.sessions
	s.mu.Lock()
	defer s.mu.Unlock()
	if fresh.Provider != s.cfg.Provider && (key == modelKey || key == exploreModelKey) {
		return used, nil
	}
	if fresh.Provider != s.cfg.Provider {
		if fresh, err = fresh.WithProvider(configSources(r.configFile), s.cfg.Provider); err != nil {
			return tui.InUse{}, err
		}
		used.Effort = fresh.Effort
	}
	now, saved := reflect.ValueOf(&s.cfg).Elem(), reflect.ValueOf(fresh)
	for name, when := range savedKeys {
		if keyOfField(name, s.cfg.Provider) != key {
			continue
		}
		used.When = when
		if name == "Model" {
			r.fileModel = fresh.Model
			continue
		}
		now.FieldByName(name).Set(saved.FieldByName(name))
	}
	switch key {
	case configs.AutopilotKey:
		s.auto = fresh.Autopilot
	case configs.ReadOnlyKey:
		s.readOnly = fresh.ReadOnly
	}
	return used, s.provider.Retune(tuningOf(s.cfg))
}

func keyOfField(name, provider string) string {
	if name == "Model" {
		return modelKey
	}
	return strings.Replace(reloadKeys[name].key, providerKeyPrefix, "provider."+provider+".", 1)
}

func (r *reloader) extensionsEdited() error {
	if r.clean {
		return nil
	}
	fresh, err := loadConfig(r.configFile)
	if err != nil {
		return err
	}
	s := r.sessions
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.User.Extensions = fresh.User.Extensions
	s.reloadExtensions = true
	return nil
}

func (r *reloader) saveModel(ctx context.Context, id string) error {
	fresh, err := loadConfig(r.configFile)
	if err != nil {
		return err
	}
	r.sessions.mu.Lock()
	running := r.sessions.cfg.Provider
	r.sessions.mu.Unlock()
	if fresh.Provider != running {
		return fmt.Errorf("provider.name is now %s, %s, so a model of %s isn't saved as model.id", providerWirings[fresh.Provider].label, fromNextNew, providerWirings[running].label)
	}
	if _, err := configs.SetValue(ctx, configSources(r.configFile), modelKey, id); err != nil {
		return err
	}
	r.sessions.mu.Lock()
	defer r.sessions.mu.Unlock()
	r.fileModel = id
	return nil
}

func (r *reloader) reloadAllowlist(fresh configs.User) ([]string, error) {
	var changed []string
	if !reflect.DeepEqual(r.allowlist.Current(), fresh.Allowlist()) {
		changed = append(changed, "permissions.allow")
	}
	if !slices.Equal(r.allowlist.MCPTools(), fresh.AllowMCPTools) {
		changed = append(changed, permission.MCPAllowKey)
	}
	if !slices.Equal(r.allowlist.ExtensionTools(), fresh.AllowExtensionTools) {
		changed = append(changed, permission.ExtensionAllowKey)
	}
	if len(changed) == 0 {
		return nil, nil
	}
	before := r.allowlist.lists()
	r.allowlist.restore(listsOf(fresh))
	s := r.sessions
	s.mu.Lock()
	policy := s.policy
	s.mu.Unlock()
	if policy == nil {
		return changed, nil
	}
	if err := policy.Record(s.ctx, permission.TriggerReload); err != nil {
		r.allowlist.restore(before)
		return nil, fmt.Errorf("the allowlist wasn't reloaded: %w", err)
	}
	return changed, nil
}

func reloadedConfig(old, fresh configs.Config) (configs.Config, tui.Reloaded, error) {
	next := fresh
	var out tui.Reloaded
	oldValue, freshValue, nextValue := reflect.ValueOf(old), reflect.ValueOf(fresh), reflect.ValueOf(&next).Elem()
	for _, field := range reflect.VisibleFields(oldValue.Type()) {
		name := field.Name
		if field.Anonymous || reloadedApart[name] {
			continue
		}
		oldField, freshField := oldValue.FieldByIndex(field.Index), freshValue.FieldByIndex(field.Index)
		changed := !reflect.DeepEqual(oldField.Interface(), freshField.Interface())
		k, known := reloadKeys[name]
		if !known && !namedApart[name] {
			return old, tui.Reloaded{}, fmt.Errorf("/reload has no rule for the setting %s; this is a bug in Zest", name)
		}
		ownKey := strings.HasPrefix(k.key, providerKeyPrefix)
		k.key = strings.Replace(k.key, providerKeyPrefix, "provider."+old.Provider+".", 1)
		if namedApart[name] || k.when == afterRestart {
			nextValue.FieldByIndex(field.Index).Set(oldField)
		}
		if !changed || namedApart[name] || ownKey && old.Provider != fresh.Provider {
			continue
		}
		switch {
		case k.when == fromNextRequest:
			out.NextRequest = append(out.NextRequest, k.key)
		case k.when == fromNextSession:
			out.NextSession = append(out.NextSession, k.key)
		case !slices.Contains(out.Restart, k.key):
			out.Restart = append(out.Restart, k.key)
		}
	}
	out.Restart = append(out.Restart, fresh.Telemetry.ChangedKeys(old.Telemetry)...)
	next.Model = old.Model
	next.OtherKeyEnvs = keyVariablesOfBoth(old, fresh)
	next.Paths = old.Paths
	return next, out, nil
}

func changedProviderKeys(name string, before, now map[string]any) ([]string, error) {
	fromFile := func(string) string { return "" }
	was, err := providerWirings[name].decode(before, fromFile)
	if err != nil {
		return nil, err
	}
	is, err := providerWirings[name].decode(now, fromFile)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, k := range []struct {
		key     string
		changed bool
	}{
		{"api_key_env", was.APIKeyEnv != is.APIKeyEnv},
		{"key_source", was.KeySource != is.KeySource},
		{"base_url", was.BaseURL != is.BaseURL},
		{"effort", was.Effort != is.Effort},
		{"max_retries", was.MaxRetries != is.MaxRetries},
	} {
		if k.changed {
			keys = append(keys, "provider."+name+"."+k.key)
		}
	}
	return keys, nil
}

func moduleChanged(entries []configs.Extension) bool {
	return slices.ContainsFunc(entries, func(e configs.Extension) bool { return e.Enabled && fileState(e) != "" })
}

func extensionsChanged(old, fresh configs.User) []string {
	var changed []string
	if !reflect.DeepEqual(old.Hooks, fresh.Hooks) {
		changed = append(changed, "hooks")
	}
	if !reflect.DeepEqual(old.Tools, fresh.Tools) {
		changed = append(changed, "tools")
	}
	return changed
}

type allowLists struct {
	list     permission.Allowlist
	mcpTools []permission.MCPAllowEntry
	extTools []permission.ExtensionAllowEntry
}

func listsOf(user configs.User) allowLists {
	return allowLists{list: user.Allowlist(), mcpTools: slices.Clone(user.AllowMCPTools), extTools: slices.Clone(user.AllowExtensionTools)}
}

func (u *userConfig) lists() allowLists {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.allowLists
}

func (u *userConfig) restore(l allowLists) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.allowLists = l
}
