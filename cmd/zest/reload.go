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
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	maxListedTheme = 200
	themeNameRule  = "its file name isn't a theme name, which is " + configs.ThemeNameShape + ", followed by .json"
	fromNextNew    = "from the next session"
	extensionsPart = "extensions"
)

type themeFiles struct {
	paths configs.Paths
}

var _ tui.Themes = themeFiles{}

func newThemeFiles(paths configs.Paths) themeFiles {
	return themeFiles{paths: paths}
}

func (t themeFiles) Folder() string {
	return t.paths.Themes()
}

func (t themeFiles) Load(name string) (tui.Theme, error) {
	if tui.IsBuiltInTheme(name) {
		return tui.BuiltInTheme(name, standardLook())
	}
	if !configs.ValidThemeName(name) {
		return tui.Theme{}, fmt.Errorf("%q isn't a theme name: a name is %s", name, configs.ThemeNameShape)
	}
	return tui.ReadTheme(t.Folder(), name, standardLook())
}

func (t themeFiles) List() ([]tui.ThemeInfo, error) {
	var list []tui.ThemeInfo
	for _, name := range tui.BuiltInThemeNames() {
		list = append(list, tui.ThemeInfo{Name: name, BuiltIn: true})
	}
	entries, err := os.ReadDir(t.Folder())
	if errors.Is(err, fs.ErrNotExist) {
		return list, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %s", t.Folder(), pathFailure(err))
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), tui.ThemeFileSuffix)
		if !ok || tui.IsBuiltInTheme(name) || strings.HasPrefix(name, ".") {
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
		theme, err := tui.ReadTheme(t.Folder(), name, standardLook())
		if fe, isFile := errors.AsType[*tui.FileError](err); isFile {
			info.Problem = fe.Problem
		} else if err != nil {
			info.Problem = err.Error()
		}
		info.Appearance, info.Hides = theme.Appearance(), theme.Hidden()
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
		return tui.Theme{}, conversation.OwnErrorf("%w; `zest config set %s default` goes back to the default theme", err, themeKey)
	}
	return theme, nil
}

type reloadTiming int

const (
	fromNextRequest reloadTiming = iota
	onReload
	withNew
	atStart
)

type readingFor int

const (
	settingsOnly readingFor = iota
	openSessionToo
	newSessionToo
)

type reading struct {
	of  readingFor
	own bool
}

var (
	forSettings      = reading{of: settingsOnly, own: true}
	forOpenSession   = reading{of: openSessionToo}
	forOwnChanges    = reading{of: openSessionToo, own: true}
	forNewSession    = reading{of: newSessionToo}
	forOwnNewSession = reading{of: newSessionToo, own: true}
)

func newSessionReading(own bool) reading {
	if own {
		return forOwnNewSession
	}
	return forNewSession
}

type reloadKey struct {
	key  string
	when reloadTiming
}

const (
	providerPrefix    = "provider."
	providerKeyPrefix = providerPrefix + "<name>."
	keySourceField    = "key_source"
)

func providerKeysPrefix(name string) string {
	return providerPrefix + name + "."
}

var reloadKeys = map[string]reloadKey{
	"MaxOutputTokens":      {"model.max_output_tokens", fromNextRequest},
	"MaxTurns":             {"agent.max_turns", fromNextRequest},
	"MaxToolCalls":         {"agent.max_tool_calls", fromNextRequest},
	"MaxRunCostMicroUSD":   {configs.RunCostKey, fromNextRequest},
	"Shell":                {"shell.executable", onReload},
	"ShellTimeout":         {"shell.timeout_seconds", onReload},
	"MaxOutputBytes":       {"shell.max_output_bytes", onReload},
	"Provider":             {configs.ProviderNameKey, withNew},
	"APIKeyEnv":            {providerKeyPrefix + "api_key_env", withNew},
	"BaseURL":              {providerKeyPrefix + "base_url", withNew},
	"CompactAtTokens":      {"context.compact_at_tokens", onReload},
	"RetentionDays":        {"sessions.retention_days", atStart},
	"KeySource":            {providerKeyPrefix + keySourceField, withNew},
	"BaseURLFrom":          {providerKeyPrefix + "base_url", withNew},
	"Effort":               {providerKeyPrefix + "effort", onReload},
	"ShellRunner":          {"shell.runner", atStart},
	"Compaction":           {"context.compaction", onReload},
	"IsolateImage":         {"isolate.image", atStart},
	"UpdatesCheck":         {"updates.check", atStart},
	"Web":                  {"web.enabled", onReload},
	"Builder":              {"agent.builder", onReload},
	"Autopilot":            {"agent.autopilot", onReload},
	"ReadOnly":             {"agent.read_only", onReload},
	"MCPServers":           {serversKey, onReload},
	"MaxRetries":           {providerKeyPrefix + "max_retries", onReload},
	"MaxRetryWait":         {providerKeyPrefix + "max_retry_wait_seconds", onReload},
	"Server":               {providerKeyPrefix + configs.ServerModelsField, onReload},
	"SilenceTimeout":       {providerKeyPrefix + "silence_timeout_seconds", onReload},
	"PromptHistory":        {"ui.prompt_history", onReload},
	"ExploreModel":         {"explore.model", onReload},
	"BuilderModel":         {"builder.model", onReload},
	"ReadMaxLines":         {"read.max_lines", onReload},
	"ReadMaxLineChars":     {"read.max_line_chars", onReload},
	"Undo":                 {"undo.enabled", onReload},
	"InstructionsMaxBytes": {"instructions.max_bytes", onReload},
	"WatchNotice":          {"shell.watch_notice_seconds", onReload},
	"WatchRepeat":          {"shell.watch_repeat_seconds", onReload},
}

var namedApart = map[string]bool{"OtherKeyEnvs": true, "ProviderKeySources": true, "Telemetry": true}

var reloadedApart = map[string]string{
	"Model":           modelKey,
	"Theme":           themeKey,
	"Notify":          notifyKey,
	"SettingsScope":   "ui.settings_scope",
	"Verbosity":       verbosityKey,
	"ContextUsage":    "ui.context_usage",
	"ModesPlace":      "ui.modes_place",
	"Suggestions":     "ui.suggestions",
	"HighlightCode":   "ui.highlight_code",
	"PasteChipLines":  "ui.paste_chip_lines",
	"PasteChipChars":  "ui.paste_chip_chars",
	"ResumedMessages": "ui.resumed_messages",
	"ResumedLines":    "ui.resumed_lines",
	"MostUsed":        "ui.most_used",
	"CommandsKey":     screen.KeyOfCommands,
	"Keys":            screen.KeysTable,
}

var notSettings = map[string]bool{"User": true, "Paths": true}

func displayOf(cfg configs.Config) tui.Display {
	return tui.Display{
		ContextUsage:    cfg.ContextUsage,
		Suggestions:     cfg.Suggestions,
		HighlightCode:   cfg.HighlightCode,
		PasteChipLines:  cfg.PasteChipLines,
		PasteChipChars:  cfg.PasteChipChars,
		ResumedMessages: cfg.ResumedMessages,
		ResumedLines:    cfg.ResumedLines,
		MostUsed:        cfg.MostUsed,
		CommandsKey:     cfg.CommandsKey,
		Keys:            keysOf(cfg.Keys),
		ModesPlace:      cfg.ModesPlace,
	}
}

func (k reloadKey) timing(sameService bool) reloadTiming {
	if ofProvider(k.key) && k.when == onReload && !sameService {
		return withNew
	}
	return k.when
}

func ofProvider(key string) bool {
	return strings.HasPrefix(key, providerPrefix) || key == modelKey || key == exploreModelKey || key == builderModelKey
}

type reloader struct {
	sessions   *uiSessions
	allowlist  *userConfig
	themes     themeFiles
	configFile string
	flagModel  string
	fileModel  knownModel
	flagEffort string
	flagAuto   bool
	flagRead   bool
	clean      bool
}

type reloadPlan struct {
	fresh             configs.Config
	next              configs.Config
	out               tui.Reloaded
	nextProvider      string
	restartExtensions bool
	recordsPolicy     bool
	changed           bool
}

func (p reloadPlan) waitingBeside(inUse configs.Config) waitingProvider {
	return waitingProvider{name: p.nextProvider, differs: p.nextProvider != "", elsewhere: !sameService(inUse, p.fresh)}
}

func (p reloadPlan) changes(key string) bool {
	return slices.Contains(p.out.OnReload, key)
}

func (r *reloader) reload() (tui.Reloaded, error) {
	plan, err := r.read(forSettings)
	if err != nil {
		return tui.Reloaded{}, err
	}
	if plan.recordsPolicy {
		if err := r.recordAllowlist(plan.fresh.User); err != nil {
			return tui.Reloaded{}, err
		}
	}
	r.sessions.mu.Lock()
	r.sessions.waiting = plan.waitingBeside(r.sessions.cfg)
	r.sessions.cfg = plan.next
	r.sessions.forgetChangedPick(plan.fresh)
	r.sessions.theme = &plan.out.Theme
	policy := r.sessions.policy
	r.sessions.mu.Unlock()
	r.allowlist.replace(rulesOf(plan.fresh.User))
	r.sessions.setup.usesSettings(r.sessions.ctx, plan.fresh, plan.out.Theme)
	plan.out.Notices = agentdomain.Notices(r.sessions.rules.changed(r.sessions.ctx), ruleHints...)
	if policy != nil {
		err = policy.DropRefusedAutopilot(r.sessions.ctx)
	}
	return plan.out, err
}

func (r *reloader) read(why reading) (reloadPlan, error) {
	s := r.sessions
	s.mu.Lock()
	old, tables, active, root := s.cfg, maps.Clone(s.providerTables), s.extensions.active, s.root
	waiting, picked, fileModel, keys := s.waiting, s.picked, r.fileModel, s.keys
	inUse := s.theme
	s.mu.Unlock()
	fresh, err := r.config(why)
	if err != nil {
		if userErr, ok := errors.AsType[*configs.UserConfigError](err); ok {
			err = &tui.FileError{What: "config", Path: userErr.Path, Problem: userErr.Problem, Own: userErr.OwnWords()}
		}
		if !waiting.differs {
			return reloadPlan{}, err
		}
		return reloadPlan{nextProvider: waiting.name}, err
	}
	if r.clean {
		fresh = cleanConfig(fresh)
	}
	nextProvider, keyFrom := "", ""
	if differentWay(old, fresh) {
		nextProvider = fresh.Provider
	} else if to, moved := keyMoved(s.ctx, fresh, keys); moved {
		nextProvider, keyFrom = fresh.Provider, to
	}
	onlyWaiting := reloadPlan{nextProvider: nextProvider}
	if sameService(old, fresh) {
		if err := formatNotSet(fresh); err != nil {
			return onlyWaiting, err
		}
	}
	theme, err := checkReloadable(fresh, r.themesFor(why, inUse), old.Shell, root)
	if err != nil {
		return onlyWaiting, err
	}
	if r.flagEffort != "" && old.Effort == r.flagEffort {
		fresh.Effort = r.flagEffort
	}
	if r.flagAuto {
		fresh.Autopilot = old.Autopilot
	}
	if r.flagRead {
		fresh.ReadOnly = old.ReadOnly
	}
	next, out, err := reloadedConfig(old, fresh, why, s.isolate)
	if err != nil {
		return onlyWaiting, err
	}
	out.Provider = fresh.Provider
	for _, name := range slices.Compact(slices.Sorted(slices.Values(slices.Concat(providerNames(old), providerNames(fresh))))) {
		if name == old.Provider && name == fresh.Provider || !slices.Contains(providerNames(fresh), name) {
			continue
		}
		keys, err := changedProviderKeys(name, tables[name], fresh.User.Providers[name])
		if err != nil {
			return onlyWaiting, err
		}
		if name == fresh.Provider {
			out.WithNew = append(out.WithNew, keys...)
		} else {
			out.OnSwitch = append(out.OnSwitch, keys...)
		}
	}
	if why.of == newSessionToo {
		out.WithNew = slices.DeleteFunc(out.WithNew, func(key string) bool { return saidWithNew(key, old, fresh, picked) })
	}
	extensions := extensionsChanged(old.User, fresh.User)
	changedExtensions := !reflect.DeepEqual(old.User.Extensions, fresh.User.Extensions) || !why.own && moduleChanged(fresh.User.Extensions)
	restartExtensions := changedExtensions || !why.own && slices.ContainsFunc(active, isUnavailable)
	if changedExtensions {
		extensions = append(extensions, extensionsPart)
	}
	if keyFrom != "" && why.of != newSessionToo {
		out.WithNew = append(out.WithNew, "the API key from "+s.sanitizer.Reveal(keyFrom))
	}
	if r.flagModel == "" && fileModel.differsIn(fresh) && sameService(old, fresh) {
		out.Model = fresh.Model
		out.OnReload = append([]string{modelKey}, out.OnReload...)
		if why.of != settingsOnly {
			next.Model = fresh.Model
		}
	}
	out.OnReload = append(out.OnReload, extensions...)
	allowed, others := r.changedLists(fresh.User)
	out.NextRequest = slices.Concat(allowed, others, out.NextRequest)
	before := old
	before.OtherKeyEnvs = next.OtherKeyEnvs
	out.Theme = theme
	out.Notify = fresh.Notify
	out.Scope = fresh.SettingsScope
	out.Verbosity = fresh.Verbosity
	out.Display = displayOf(fresh)
	out.PromptHistory = next.PromptHistory
	out.Effort = next.Effort
	out.MaxOutputTokens = next.MaxOutputTokens
	out.Limits = agentdomain.Limits{
		MaxTurns:           next.MaxTurns,
		MaxToolCalls:       next.MaxToolCalls,
		MaxRunCostMicroUSD: next.MaxRunCostMicroUSD,
	}
	return reloadPlan{
		fresh:             fresh,
		next:              next,
		out:               out,
		nextProvider:      nextProvider,
		restartExtensions: restartExtensions,
		recordsPolicy:     len(allowed) > 0,
		changed:           !reflect.DeepEqual(before, next) || len(allowed)+len(others) > 0 || nextProvider != waiting.name || restartExtensions,
	}, nil
}

func (r *reloader) config(why reading) (configs.Config, error) {
	if why.own {
		return r.allowlist.own.config()
	}
	return loadConfig(r.configFile)
}

func (r *reloader) themesFor(why reading, inUse *tui.Theme) func(name string) (tui.Theme, error) {
	return func(name string) (tui.Theme, error) {
		if why.own && inUse != nil && name == inUse.Name() {
			return *inUse, nil
		}
		return r.themes.Load(name)
	}
}

func checkReloadable(fresh configs.Config, load func(name string) (tui.Theme, error), shellInUse, root string) (tui.Theme, error) {
	if err := checkModelSettings(fresh); err != nil {
		return tui.Theme{}, &tui.FileError{What: "config", Path: fresh.Paths.UserConfig(), Problem: err.Error(), Own: conversation.OwnWords(err)}
	}
	theme, err := load(fresh.Theme)
	if err != nil {
		return tui.Theme{}, err
	}
	if fresh.Shell != shellInUse {
		if err := locateShell(fresh.Shell, root); err != nil {
			return tui.Theme{}, &tui.FileError{What: "config", Path: fresh.Paths.UserConfig(), Problem: err.Error(), Own: conversation.OwnWords(err)}
		}
	}
	return theme, nil
}

func saidWithNew(key string, old, fresh configs.Config, picked providerWay) bool {
	if key == configs.ProviderNameKey {
		return true
	}
	return !sameService(old, fresh) && wayOf(fresh) == picked && key == providerKeysPrefix(picked.provider)+keySourceField
}

func (r *reloader) use(plan reloadPlan) {
	s := r.sessions
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadExtensions = plan.restartExtensions
	s.waiting = plan.waitingBeside(s.cfg)
	s.forgetChangedPick(plan.fresh)
	r.fileModel, s.theme = r.fileModel.nowIn(plan.fresh), &plan.out.Theme
	s.cfg = plan.next
	if plan.changes(configs.AutopilotKey) {
		s.auto = plan.fresh.Autopilot
	}
	if plan.changes(configs.ReadOnlyKey) {
		s.readOnly = plan.fresh.ReadOnly
	}
	if plan.changes(shellKey) {
		s.retireShells()
	}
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
	"BuilderModel":    tui.KeyNextRequest,
	"Compaction":      tui.KeyNextRequest,
	"CompactAtTokens": tui.KeyNextRequest,
	"MaxRetries":      tui.KeyNextRequest,
	"MaxRetryWait":    tui.KeyNextRequest,
	"SilenceTimeout":  tui.KeyNextRequest,
}

func (r *reloader) useKey(key string) (tui.InUse, error) {
	if _, err := loadConfig(r.configFile); err != nil {
		return tui.InUse{}, err
	}
	fresh, err := r.allowlist.own.config()
	if err != nil {
		return tui.InUse{}, err
	}
	used := tui.InUse{Autopilot: fresh.Autopilot, ReadOnly: fresh.ReadOnly, Builder: fresh.Builder, Web: fresh.Web, Model: fresh.Model, Effort: fresh.Effort, ExploreModel: fresh.ExploreModel, BuilderModel: fresh.BuilderModel, PromptHistory: fresh.PromptHistory}
	s := r.sessions
	s.mu.Lock()
	defer s.mu.Unlock()
	if fresh.Provider != s.cfg.Provider && (key == modelKey || key == exploreModelKey || key == builderModelKey) {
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
			r.fileModel = knownModel{id: fresh.Model}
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
	return strings.Replace(reloadKeys[name].key, providerKeyPrefix, providerKeysPrefix(provider), 1)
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
		return conversation.OwnErrorf("%s is the provider "+fromNextNew+", so a model of %s isn't saved", providerLabel(fresh.Provider), providerLabel(running))
	}
	if err := saveModelChoice(ctx, r.allowlist.own.sources(), fresh, id); err != nil {
		return err
	}
	if isServer(fresh) {
		r.sessions.tookTable(fresh.Provider)
	}
	r.sessions.mu.Lock()
	defer r.sessions.mu.Unlock()
	r.fileModel = knownModel{id: id}
	return nil
}

func (r *reloader) changedLists(fresh configs.User) (allowed, others []string) {
	now, wanted := r.allowlist.rules(), rulesOf(fresh)
	if !slices.Equal(now.asks, wanted.asks) {
		allowed = append(allowed, configs.AskKindsKey)
	}
	if !reflect.DeepEqual(now.list, wanted.list) {
		allowed = append(allowed, "permissions.allow")
	}
	if !slices.Equal(now.mcpTools, wanted.mcpTools) {
		allowed = append(allowed, permission.MCPAllowKey)
	}
	if !slices.Equal(now.extTools, wanted.extTools) {
		allowed = append(allowed, permission.ExtensionAllowKey)
	}
	if !reflect.DeepEqual(now.deny, wanted.deny) {
		others = append(others, "permissions.deny")
	}
	if !reflect.DeepEqual(now.ask, wanted.ask) {
		others = append(others, "permissions.ask")
	}
	return allowed, others
}

func (r *reloader) recordAllowlist(fresh configs.User) error {
	s := r.sessions
	s.mu.Lock()
	policy := s.policy
	s.mu.Unlock()
	if policy == nil {
		return nil
	}
	before := r.allowlist.rules()
	wanted := before
	wanted.allowLists, wanted.asks = listsOf(fresh), fresh.AskKinds()
	r.allowlist.replace(wanted)
	if err := policy.Record(s.ctx, permission.TriggerReload); err != nil {
		r.allowlist.replace(before)
		return fmt.Errorf("the permission rules weren't reloaded: %w", err)
	}
	return nil
}

func reloadedConfig(old, fresh configs.Config, why reading, isolated bool) (configs.Config, tui.Reloaded, error) {
	next := fresh
	if why.of == settingsOnly {
		next.User.Hooks, next.User.Tools, next.User.Items, next.User.Extensions = old.User.Hooks, old.User.Tools, old.User.Items, old.User.Extensions
	}
	var out tui.Reloaded
	oldValue, freshValue, nextValue := reflect.ValueOf(old), reflect.ValueOf(fresh), reflect.ValueOf(&next).Elem()
	for _, field := range reflect.VisibleFields(oldValue.Type()) {
		name := field.Name
		if _, apart := reloadedApart[name]; field.Anonymous || apart || notSettings[name] {
			continue
		}
		oldField, freshField := oldValue.FieldByIndex(field.Index), freshValue.FieldByIndex(field.Index)
		changed := !reflect.DeepEqual(oldField.Interface(), freshField.Interface())
		k, known := reloadKeys[name]
		if !known && !namedApart[name] {
			return old, tui.Reloaded{}, conversation.OwnErrorf("`/reload` has no rule for the setting %s; this is a bug in Zest", name)
		}
		when := k.timing(sameService(old, fresh))
		ownKey := strings.HasPrefix(k.key, providerKeyPrefix)
		k.key = strings.Replace(k.key, providerKeyPrefix, providerKeysPrefix(old.Provider), 1)
		if name == "Shell" && isolated && why.of != newSessionToo {
			when = withNew
		}
		if namedApart[name] || when == withNew || when == atStart || when == onReload && why.of == settingsOnly {
			nextValue.FieldByIndex(field.Index).Set(oldField)
		}
		if !changed || namedApart[name] || ownKey && old.Provider != fresh.Provider {
			continue
		}
		switch when {
		case fromNextRequest:
			out.NextRequest = append(out.NextRequest, k.key)
		case onReload:
			out.OnReload = append(out.OnReload, k.key)
		case withNew:
			if !slices.Contains(out.WithNew, k.key) {
				out.WithNew = append(out.WithNew, k.key)
			}
		case atStart:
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
	wiring, known := wiringNamed(name)
	if !known {
		return nil, fmt.Errorf("unknown provider %q", name)
	}
	was, err := wiring.decode(before, fromFile)
	if err != nil {
		return nil, err
	}
	is, err := wiring.decode(now, fromFile)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, k := range []struct {
		key     string
		changed bool
	}{
		{"api_key_env", was.APIKeyEnv != is.APIKeyEnv},
		{keySourceField, was.KeySource != is.KeySource},
		{"base_url", was.BaseURL != is.BaseURL},
		{"effort", was.Effort != is.Effort},
		{"max_retries", was.MaxRetries != is.MaxRetries},
		{"max_retry_wait_seconds", was.MaxRetryWait != is.MaxRetryWait},
		{configs.ServerModelsField, !reflect.DeepEqual(was.Server, is.Server)},
		{"silence_timeout_seconds", was.SilenceTimeout != is.SilenceTimeout},
	} {
		if k.changed {
			keys = append(keys, providerKeysPrefix(name)+k.key)
		}
	}
	return keys, nil
}

func isUnavailable(e agentdomain.ActiveExtension) bool {
	return e.Unavailable != ""
}

func (p *reloadPlan) namesExtensionsBack(before, now []agentdomain.ActiveExtension) {
	back := slices.ContainsFunc(now, func(e agentdomain.ActiveExtension) bool {
		return !isUnavailable(e) && slices.ContainsFunc(before, func(b agentdomain.ActiveExtension) bool { return b.Name == e.Name && isUnavailable(b) })
	})
	if back && !p.changes(extensionsPart) {
		p.out.OnReload = append(p.out.OnReload, extensionsPart)
	}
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
	if !reflect.DeepEqual(old.Items, fresh.Items) {
		changed = append(changed, configs.ItemsKey)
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
