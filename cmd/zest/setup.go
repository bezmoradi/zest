package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	modelKey        = "model.id"
	themeKey        = "ui.theme"
	verbosityKey    = "ui.verbosity"
	shellKey        = "shell.executable"
	exploreModelKey = "explore.model"
	builderModelKey = "builder.model"
	notifyKey       = "ui.notify"
	webKey          = "web.enabled"
	serversKey      = "mcp.servers"
	setupDone       = "Setup is done."
	setupSettings   = "Change these later with `/settings`."
	setupGuide      = " New to Zest? Type `/zest`."
	keyFileName     = "the key file"
	keychainName    = "the system keychain"
)

func newSetupCommand(stderr io.Writer, exitCode *int, load configLoader, sources func() configs.Sources) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Set up the provider, API key or sign-in, and model for an editor",
		Long: "`zest acp setup` is the sign-in an editor runs in a terminal. It opens Zest's\n" +
			"welcome screen, which asks for the provider, its API key (hidden) or, with\n" +
			"OpenAI, a sign-in in your browser, and the model, and writes each answer you\n" +
			"change. Enter keeps what is set now. Ctrl+C stops it; what it already wrote\n" +
			"stays. `/settings` in a zest session changes the rest.",
		Args: exactArgs(0, "`zest acp setup` takes no arguments: it asks its questions on a terminal"),
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			cfg, err := load()
			if err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			tty, err := openTerminal("`zest acp setup` asks its questions on a terminal", "")
			if err != nil {
				return err
			}
			defer func() {
				if cerr := tty.Close(); cerr != nil {
					*exitCode = agentdomain.ExitError
					err = errors.Join(err, fmt.Errorf("closing the terminal: %w", cerr))
				}
			}()
			if _, *exitCode, err = runWelcome(cmd.Context(), cfg, sources(), tty, tty, setupDone); err != nil {
				return err
			}
			if cfg, err = configs.Load(sources()); err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			if _, _, code, err := testedAtStart(cmd.Context(), sources(), cfg, setupDone, tty, tty); err != nil {
				*exitCode = code
				return err
			}
			return printSavedWarnings(stderr, newSanitizer(), sources(), modelKey)
		},
	}
}

func offerSetup(ctx context.Context, configFile string, cfg configs.Config, closing string, in, out *os.File) (configs.Config, *tui.Welcomed, int, error) {
	sources := newKeySources(cfg)
	if _, err := sources.writer(); err != nil {
		return cfg, nil, agentdomain.ExitSuccess, nil
	}
	if _, err := sources.selectStore(ctx, cfg); !errors.Is(err, keydomain.ErrKeyMissing) {
		return cfg, nil, agentdomain.ExitSuccess, nil
	}
	welcomed, code, err := runWelcome(ctx, cfg, configSources(configFile), in, out, closing)
	if err != nil {
		return cfg, nil, code, err
	}
	fresh, err := loadConfig(configFile)
	if err != nil {
		return cfg, nil, agentdomain.ExitUsage, err
	}
	return fresh, welcomed, agentdomain.ExitSuccess, nil
}

func testedAtStart(ctx context.Context, src configs.Sources, cfg configs.Config, closing string, in, out *os.File) (configs.Config, *tui.Welcomed, int, error) {
	untested, model, err := untestedOn(ctx, src, cfg, nothingMore)
	if err != nil || untested == nil {
		return cfg, nil, agentdomain.ExitUsage, err
	}
	welcomed, code, err := showWelcome(ctx, cfg, tui.WelcomeConfig{Test: untested, TestModel: model, In: in, Out: out, Closing: func() string { return closing }})
	if err != nil {
		return cfg, nil, code, err
	}
	fresh, err := configs.Load(src)
	if err != nil {
		return cfg, nil, agentdomain.ExitUsage, err
	}
	cfg.Server, cfg.User.Providers = fresh.Server, fresh.User.Providers
	return cfg, welcomed, agentdomain.ExitSuccess, nil
}

func runWelcome(ctx context.Context, cfg configs.Config, src configs.Sources, in, out *os.File, closing string) (*tui.Welcomed, int, error) {
	return showWelcome(ctx, cfg, tui.WelcomeConfig{
		In:        in,
		Out:       out,
		Providers: welcomeProviders(ctx, cfg, src),
		Provider:  cfg.Provider,
		SaveProvider: func(ctx context.Context, name string) error {
			return saveWelcomeProvider(ctx, src, name)
		},
		Server: serverSetup(src),
		SaveModel: func(ctx context.Context, id string) error {
			saved, err := configs.Load(src)
			if err != nil {
				return err
			}
			return saveModelChoice(ctx, src, saved, id)
		},
		Closing: func() string { return closingOnceTested(src, closing) },
	})
}

func closingOnceTested(src configs.Sources, closing string) string {
	cfg, err := configs.Load(src)
	if err != nil {
		return ""
	}
	if due, err := testDue(cfg); err != nil || due {
		return ""
	}
	return closing
}

func showWelcome(ctx context.Context, cfg configs.Config, welcomeConfig tui.WelcomeConfig) (*tui.Welcomed, int, error) {
	theme, err := themeAtStart(cfg)
	if err != nil {
		return nil, agentdomain.ExitUsage, err
	}
	welcomeConfig.Sanitizer, welcomeConfig.Theme = newSanitizer(), theme
	var welcomed *tui.Welcomed
	err = withTerminalModes(func() error {
		var err error
		welcomed, err = tui.Welcome(ctx, welcomeConfig)
		return err
	})
	switch {
	case errors.Is(err, tui.ErrWelcomeStopped):
		return nil, agentdomain.ExitInterrupted, err
	case err != nil:
		return nil, configWriteExit(err), err
	}
	return welcomed, agentdomain.ExitSuccess, nil
}

func welcomeProviders(ctx context.Context, cfg configs.Config, src configs.Sources) []tui.WelcomeProvider {
	var providers []tui.WelcomeProvider
	for _, choice := range uiProviders(cfg) {
		pc := cfg
		if choice.Name != cfg.Provider {
			other := cfg
			if wiring, _ := wiringNamed(choice.Name); !wiring.takes(other.User.Model) {
				other.User.Model = ""
			}
			var err error
			if pc, err = withProviderOf(other, src, choice.Name); err != nil {
				providers = append(providers, tui.WelcomeProvider{Name: choice.Name, Label: choice.Label, Problem: err})
				continue
			}
		}
		keyed := withoutPlan(pc)
		if onPlan(pc) && !wiringOf(keyed).has(keyed.Model) {
			keyed.Model = responses.OpenAI.DefaultModel
		}
		providers = append(providers, tui.WelcomeProvider{
			Name:       choice.Name,
			Label:      choice.Label,
			Key:        welcomeKey(ctx, pc, src),
			SignIn:     signInWayOf(pc, src),
			Models:     welcomeModels(keyed),
			ReadModels: welcomeReader(keyed),
			Model:      keyed.Model,
			Defaults:   welcomeDefaults(pc),
		})
	}
	slices.SortStableFunc(providers, func(a, b tui.WelcomeProvider) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return providers
}

func welcomeModels(cfg configs.Config) []tui.ModelChoice {
	models := uiModels(cfg)
	if slices.ContainsFunc(models, func(c tui.ModelChoice) bool { return c.ID == cfg.Model }) {
		return models
	}
	return append([]tui.ModelChoice{{ID: cfg.Model, Name: cfg.Model, About: "Set in the config file"}}, models...)
}

func saveWelcomeProvider(ctx context.Context, src configs.Sources, name string) error {
	before, err := configs.Load(src)
	if err != nil {
		return err
	}
	if _, err := configs.SetValue(ctx, src, configs.ProviderNameKey, name); err != nil {
		return err
	}
	if before.Provider == name {
		return nil
	}
	cfg, err := configs.Load(src)
	if err != nil {
		return err
	}
	if cfg.User.Model == "" || !isServer(cfg) && wiringOf(cfg).takes(cfg.User.Model) {
		return nil
	}
	_, err = configs.UnsetValue(ctx, src, modelKey)
	return err
}

func welcomeKey(ctx context.Context, cfg configs.Config, src configs.Sources) tui.ProviderKey {
	sources := newKeySources(withoutPlan(cfg))
	var key tui.ProviderKey
	if store, err := sources.selectStore(ctx, cfg); err == nil {
		key.From = keyInUse(ctx, store)
	}
	if isServer(cfg) && key.From == "" {
		return key
	}
	writer, err := sources.writer()
	if err != nil {
		key.Problem = err
		return key
	}
	typed := typedProviderKey(writer, src, savedConfig(src, cfg.Provider))
	typed.From = key.From
	return typed
}

func typedProviderKey(writer keyports.KeyWriter, src configs.Sources, config func() (configs.Config, error)) tui.ProviderKey {
	key := tui.ProviderKey{Where: keyFileName}
	if writer.Source() == keychainSource {
		key.Where = keychainName
	}
	key.TooLong = keydomain.CheckLength
	key.Valid = func(value string) error {
		_, err := storableKey(value)
		return err
	}
	key.Check = func(ctx context.Context, value string) error {
		cfg, err := config()
		if err != nil {
			return err
		}
		return checkTypedKey(ctx, withoutPlan(cfg), value)
	}
	key.Save = func(ctx context.Context, value string) error {
		cfg, err := config()
		if err != nil {
			return err
		}
		if err := storeTypedKey(ctx, cfg, value); err != nil {
			return err
		}
		return leavePlan(ctx, src, cfg)
	}
	return key
}

func storeTypedKey(ctx context.Context, cfg configs.Config, value string) error {
	key, err := storableKey(value)
	if err != nil {
		return err
	}
	writer, err := newKeySources(cfg).writer()
	if err != nil {
		return err
	}
	return writer.Save(ctx, key)
}

func checkTypedKey(ctx context.Context, cfg configs.Config, value string) (err error) {
	k, err := keydomain.NewKey(value)
	if err != nil {
		return err
	}
	if keysRead.add(value) && agentdomain.ShortKey(value) {
		stopped := ctx.Err
		defer func() {
			if errors.Is(err, tui.ErrKeyRejected) || stopped() != nil {
				keysRead.forget(value)
			}
		}()
	}
	provider, err := buildProvider(cfg, typedKey{key: k}, nil, nil, false)
	if err != nil {
		return err
	}
	if isServer(cfg) {
		return checkServerKey(ctx, cfg, provider)
	}
	ctx, cancel := context.WithTimeout(ctx, modelListTimeout)
	defer cancel()
	listed, err := provider.ChecksKey(ctx)
	switch {
	case errors.Is(err, conversation.ErrKeyRejected):
		if why, said := strings.CutPrefix(err.Error(), conversation.ErrKeyRejected.Error()+": "); said {
			return fmt.Errorf("%w: %s", tui.ErrKeyRejected, why)
		}
		return tui.ErrKeyRejected
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("the provider didn't answer in time")
	case err == nil && listed != nil:
		wiringOf(cfg).listed.keep(cfg.BaseURL, listed)
	}
	return err
}

type typedKey struct {
	key keydomain.Key
}

func (typedKey) Source() string {
	return "typed"
}

func (typedKey) Describe() string {
	return "the key you typed"
}

func (t typedKey) Load(context.Context) (keydomain.Key, error) {
	return t.key, nil
}

func uiModels(cfg configs.Config) []tui.ModelChoice {
	wiring := wiringOf(cfg)
	if wiring.models == nil {
		return nil
	}
	var models []tui.ModelChoice
	for _, c := range wiring.models() {
		models = append(models, tui.ModelChoice{ID: c.ID, Name: c.Name, About: c.Strength, Free: c.Free})
	}
	return models
}

func modelDisplayName(id string) string {
	for _, w := range append(slices.Collect(maps.Values(providerWirings)), chatGPTWiring) {
		for _, c := range w.models() {
			if c.ID == id {
				return strings.TrimPrefix(c.Name, tui.VendorPrefix)
			}
		}
	}
	return id
}

func welcomeDefaults(cfg configs.Config) string {
	limit := "No spending limit"
	if cfg.MaxRunCostMicroUSD > 0 {
		limit = "Spending limit " + conversation.FormatDollars(cfg.MaxRunCostMicroUSD) + " per run"
	}
	effort := cfg.Effort
	if effort == "" {
		effort = "the model's default"
	}
	theme := cfg.Theme
	if theme == "" {
		theme = "default"
	}
	return fmt.Sprintf("%s · effort: %s · theme: %s", limit, effort, theme)
}

type uiSettings struct {
	src      configs.Sources
	path     string
	provider string
	sessions *uiSessions
}

func (s uiSettings) File() string {
	return s.path
}

func (s uiSettings) Warnings(key string) (wrong, foreign error) {
	return savedWarnings(s.src, key)
}

func (s uiSettings) Limit() (string, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return "", err
	}
	return configs.FormatUSD(cfg.MaxRunCostMicroUSD), nil
}

func (s uiSettings) set(ctx context.Context, key, value string) (configs.Change, error) {
	return configs.SetValue(ctx, s.src, key, value)
}

func (s uiSettings) unset(ctx context.Context, key string) (configs.Change, error) {
	return configs.UnsetValue(ctx, s.src, key)
}

func (s uiSettings) SaveLimit(ctx context.Context, dollars string) error {
	change, err := s.set(ctx, configs.RunCostKey, dollars)
	if err != nil {
		return err
	}
	saved, err := configs.ParseRunCost(change.Literal)
	if err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.MaxRunCostMicroUSD = saved })
	return nil
}

func (s uiSettings) ValidLimit(dollars string) bool {
	return configs.ValidRunCost(dollars)
}

func (s uiSettings) ParseLimit(dollars string) (int64, error) {
	return configs.ParseRunCost(dollars)
}

func (s uiSettings) SaveEffort(ctx context.Context, level string) error {
	key := "provider." + s.provider + ".effort"
	var err error
	if level == "" {
		_, err = s.unset(ctx, key)
	} else {
		_, err = s.set(ctx, key, level)
	}
	if err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.Effort = level })
	return nil
}

func (s uiSettings) SaveTheme(ctx context.Context, name string) error {
	if _, err := s.set(ctx, themeKey, name); err != nil {
		return err
	}
	s.sessions.readsThemeAgain()
	return nil
}

func (s uiSettings) SaveVerbosity(ctx context.Context, level string) error {
	_, err := s.set(ctx, verbosityKey, level)
	return err
}

func (s uiSettings) SaveNotify(ctx context.Context, setting string) error {
	_, err := s.set(ctx, notifyKey, setting)
	return err
}

func (s uiSettings) Web() (bool, error) {
	cfg, err := loadConfig(s.src.File)
	return cfg.Web, err
}

func (s uiSettings) saveSwitch(ctx context.Context, key string, on bool, use func(*configs.Config)) error {
	if _, err := s.set(ctx, key, strconv.FormatBool(on)); err != nil {
		return err
	}
	s.sessions.useSaved(use)
	return nil
}

func (s uiSettings) SaveBuilder(ctx context.Context, on bool) error {
	return s.saveSwitch(ctx, configs.BuilderKey, on, func(cfg *configs.Config) { cfg.Builder = on })
}

func (s uiSettings) SavedAutopilot() (bool, error) {
	cfg, err := loadConfig(s.src.File)
	return cfg.Autopilot, err
}

func (s uiSettings) SaveAutopilot(ctx context.Context, on bool) error {
	return s.saveSwitch(ctx, configs.AutopilotKey, on, func(cfg *configs.Config) { cfg.Autopilot = on })
}

func (s uiSettings) StartAutopilot(on bool) {
	s.sessions.startAutopilot(on)
}

func (s uiSettings) SavedReadOnly() (bool, error) {
	cfg, err := loadConfig(s.src.File)
	return cfg.ReadOnly, err
}

func (s uiSettings) SaveReadOnly(ctx context.Context, on bool) error {
	return s.saveSwitch(ctx, configs.ReadOnlyKey, on, func(cfg *configs.Config) { cfg.ReadOnly = on })
}

func (s uiSettings) StartReadOnly(on bool) {
	s.sessions.startReadOnly(on)
}

func (s uiSettings) ConfigKeys() ([]tui.ConfigKey, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return nil, err
	}
	running := cfg
	if cfg.Provider != s.provider {
		if running, err = cfg.WithProvider(s.src, s.provider); err != nil {
			return nil, err
		}
	}
	settable := configs.SettableKeysWith(s.src, s.provider)
	var keys []tui.ConfigKey
	add := func(from configs.Config, providersOwn bool) {
		for _, setting := range from.Settings() {
			if _, ownKey := ownKeyOfSetting(setting.Key); ownKey {
				continue
			}
			if setting.Key != configs.ProviderNameKey && strings.HasPrefix(setting.Key, "provider.") != providersOwn || !slices.Contains(settable, setting.Key) {
				continue
			}
			keys = append(keys, tui.ConfigKey{Key: setting.Key, Value: editableValue(setting.Value), Note: setting.Note, State: keyState(from, setting.Key)})
		}
	}
	add(cfg, false)
	add(running, true)
	return append(keys, tui.ConfigKey{Key: configs.TelemetryHeadersKey, Value: strings.Join(cfg.Telemetry.HeaderNames(), ", "), State: tui.KeySaved}), nil
}

func keyState(cfg configs.Config, key string) tui.KeyState {
	provider := "provider." + cfg.Provider + "."
	switch {
	case key == provider+"base_url" && cfg.BaseURLFrom != "":
		return tui.KeyFromVariable
	case cfg.User.Names(key):
		return tui.KeySaved
	}
	return tui.KeyDefault
}

func (s uiSettings) KeyChoices(key string) []string {
	return configs.KeyChoices(s.src, key)
}

func (s uiSettings) DefaultOf(key string) (tui.ConfigKey, error) {
	setting, err := configs.DefaultOf(s.src, s.src.InUse(), s.provider, key)
	return tui.ConfigKey{Key: key, Value: editableValue(setting.Value), Note: setting.Note, State: keyState(configs.Config{Provider: s.provider}, key)}, err
}

func editableValue(value string) string {
	if unquoted, err := strconv.Unquote(value); err == nil {
		return unquoted
	}
	return value
}

func refusedValue(key string, err error) error {
	refused, ok := errors.AsType[*configs.UserConfigError](err)
	if !ok || !strings.HasSuffix(err.Error(), "; "+nothingWritten) {
		return err
	}
	problem := refused.Problem
	list, field := key[:strings.Index(key, ".")], key[strings.LastIndex(key, "."):]
	if entry, said, ofEntry := strings.Cut(problem, ": "+field[1:]+" "); ofEntry && strings.HasPrefix(entry, list+" entry ") {
		problem = key + " " + said
	}
	if !strings.HasPrefix(problem, key+" ") {
		return err
	}
	return errors.New(problem + "; " + nothingWritten)
}

func (s uiSettings) SetKey(ctx context.Context, key, value string) (string, error) {
	paths, err := configs.Locate(s.src)
	if err != nil {
		return "", err
	}
	if err := valueWorks(ctx, paths, key, value); err != nil {
		return "", err
	}
	change, err := s.set(ctx, key, value)
	if err != nil {
		return "", refusedValue(key, err)
	}
	saved := editableValue(change.Literal)
	s.noteKeySource(key, saved)
	return saved, nil
}

func (s uiSettings) noteKeySource(key, source string) {
	if key == providerKeysPrefix(s.provider)+keySourceField {
		s.sessions.markKeySource(s.provider, source)
	}
}

func (s uiSettings) UnsetKey(ctx context.Context, key string) (tui.KeyUnset, error) {
	before := s.src.InUse()
	change, err := s.unset(ctx, key)
	if err == nil {
		s.noteKeySource(key, "")
	}
	return tui.KeyUnset{Wrote: change.Wrote, Used: !reflect.DeepEqual(before, s.src.InUse())}, err
}

func (s uiSettings) UseKey(key string) (tui.InUse, error) {
	return s.sessions.reload.useKey(key)
}

func (s uiSettings) ListEntries(key string) ([]string, error) {
	return configs.ListEntries(s.src, key)
}

func (s uiSettings) Hooks() ([]agentdomain.Hook, []string, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return nil, nil, err
	}
	hooks := make([]agentdomain.Hook, len(cfg.User.Hooks))
	for i, h := range cfg.User.Hooks {
		hooks[i] = hookOf(h)
	}
	return hooks, configs.HookEntries(cfg.User), nil
}

func (s uiSettings) AddEntry(ctx context.Context, key, value string) (tui.EntryChange, error) {
	return entryChange(configs.AddListEntry(ctx, s.src, key, value))
}

func (s uiSettings) RemoveEntry(ctx context.Context, e tui.SavedEntry) (tui.EntryChange, error) {
	return entryChange(configs.RemoveListedEntry(ctx, s.src, e.Key, e.Label, e.Nth))
}

func (s uiSettings) RemoveEvery(ctx context.Context, key, label string) (tui.EntryChange, error) {
	return entryChange(configs.RemoveEveryEntry(ctx, s.src, key, label))
}

func entryChange(change configs.ListChange, err error) (tui.EntryChange, error) {
	return tui.EntryChange{Label: change.Entry, Warning: change.Warning, Wrote: change.Wrote}, err
}

func (s uiSettings) SavedRules() (permission.Rules, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return permission.Rules{}, err
	}
	return rulesOf(cfg.User).named(), nil
}

func (s uiSettings) TurnAskKind(ctx context.Context, name string, on bool) (tui.AskKindTurned, error) {
	turned, err := askSwitchOf(name, on)
	if err != nil {
		return tui.AskKindTurned{}, err
	}
	change, err := configs.SetAskKinds(ctx, s.src, turned.to)
	if err != nil {
		return tui.AskKindTurned{}, err
	}
	if !change.Wrote {
		return tui.AskKindTurned{Said: turned.already}, nil
	}
	return tui.AskKindTurned{Said: turned.done, Wrote: true}, nil
}

func (s uiSettings) MCPServers() ([]tui.MCPServer, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return nil, err
	}
	servers := make([]tui.MCPServer, 0, len(cfg.MCPServers))
	for _, server := range cfg.MCPServers {
		used, failed := s.sessions.mcp.stateOf(server.Name)
		servers = append(servers, tui.MCPServer{Name: server.Name, On: server.Enabled, InUse: used, Failed: failed, Own: s.sessions.turnedByUser(server)})
	}
	return servers, nil
}

func (s uiSettings) TurnMCPServer(ctx context.Context, name string, on bool) (bool, error) {
	change, err := configs.TurnMCPServer(ctx, s.src, name, on)
	return change.Wrote, err
}

func (s uiSettings) CommandTools() ([]tui.CommandTool, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return nil, err
	}
	inUse := s.src.InUse().Tools
	tools := make([]tui.CommandTool, 0, len(cfg.User.Tools))
	for _, tool := range cfg.User.Tools {
		waits := !slices.ContainsFunc(inUse, func(used configs.Tool) bool { return reflect.DeepEqual(used, tool) })
		shown := tui.CommandTool{Name: tool.Name, Key: configs.ToolTimeoutKey(tool.Name), Timeout: tool.Timeout, Own: tool.Timeout > 0, Waits: waits}
		if !shown.Own {
			shown.Timeout = cfg.ShellTimeout
		}
		tools = append(tools, shown)
	}
	return tools, nil
}

func (s uiSettings) SaveWeb(ctx context.Context, on bool) error {
	if _, err := s.set(ctx, webKey, strconv.FormatBool(on)); err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.Web = on })
	return nil
}

type providerPlan struct {
	now, next    configs.Config
	fileModel    string
	fileProvider string
	waits        []string
	fromFile     bool
}

func (s uiSettings) planProvider(name string) (providerPlan, error) {
	file, err := loadConfig(s.src.File)
	if err != nil {
		return providerPlan{}, err
	}
	if !slices.Contains(providerNames(file), name) {
		return providerPlan{}, fmt.Errorf("%q isn't a provider this Zest has", name)
	}
	nextOfFile, err := withProviderOf(file, s.src, name)
	if err != nil {
		return providerPlan{}, err
	}
	now, err := configs.Settle(s.src, s.src.InUse())
	if err != nil {
		return providerPlan{}, err
	}
	next, err := withProviderOf(now, s.src, name)
	if err != nil {
		return providerPlan{}, err
	}
	plan := providerPlan{now: now, next: next, fileModel: file.User.Model, fileProvider: file.Provider, waits: changedConnection(next, nextOfFile)}
	unusable := name != now.Provider && startableAfter(configs.ProviderNameKey, true, next) != nil && startableAfter(configs.ProviderNameKey, true, nextOfFile) == nil
	if unusable || len(plan.waits) > 0 {
		plan.now, plan.next, plan.fromFile = file, nextOfFile, true
	}
	return plan, nil
}

func (s uiSettings) withProvider(name string) (providerPlan, error) {
	plan, err := s.planProvider(name)
	if err != nil || name == plan.now.Provider {
		return plan, err
	}
	if err := startableAfter(configs.ProviderNameKey, true, plan.next); err != nil {
		return plan, fmt.Errorf("%w; nothing was written", err)
	}
	return plan, nil
}

func (s uiSettings) nextWith(name string) func() (configs.Config, error) {
	return func() (configs.Config, error) {
		plan, err := s.planProvider(name)
		return plan.next, err
	}
}

func (s uiSettings) ProviderList(ctx context.Context) ([]tui.ProviderChoice, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return nil, err
	}
	choices := uiProviders(cfg)
	for at, choice := range choices {
		choices[at].Mark = s.providerMark(ctx, choice.Name)
	}
	return choices, nil
}

func (s uiSettings) providerMark(ctx context.Context, name string) string {
	next, err := s.nextWith(name)()
	if err != nil {
		return "not usable"
	}
	mark := s.keyMark(ctx, next)
	if !isServer(next) {
		return mark
	}
	address := conversation.ShownURL(next.BaseURL)
	if mark == "" {
		return address
	}
	return address + " · " + mark
}

func (s uiSettings) keyMark(ctx context.Context, next configs.Config) string {
	if next.KeySource == keychainSource {
		return ""
	}
	store, err := newKeySources(next).selected(ctx)
	switch {
	case onPlan(next) && err == nil:
		return responses.PlanName
	case onPlan(next):
		return "signed out of ChatGPT"
	case errors.Is(err, keydomain.ErrKeyMissing):
		return "no API key"
	case err != nil:
		return "no usable API key"
	case fromVariable(store):
		return "API key from " + store.Describe()
	case isServer(next) && keyInUse(ctx, store) == "":
		return "no API key"
	}
	return "API key saved"
}

func (s uiSettings) KeyToChange(ctx context.Context, name string) (tui.KeyChange, error) {
	config := s.nextWith(name)
	cfg, err := config()
	if err != nil {
		return tui.KeyChange{}, err
	}
	label := providerLabel(name)
	sources := newKeySources(withoutPlan(cfg))
	fixed := tui.KeyChange{Answer: agentdomain.Notice{Text: fmt.Sprintf("%s's API key comes from %s, which Zest can't change: set it and start Zest again", label, sources.env.Describe())}}
	writer, err := sources.writer()
	if err != nil {
		return fixed, nil
	}
	replaces, problem := true, error(nil)
	if writer.Source() != keychainSource {
		store, err := sources.selected(ctx)
		switch {
		case err == nil && fromVariable(store):
			return fixed, nil
		case err == nil:
			replaces = !isServer(cfg) || keyInUse(ctx, store) != ""
		case errors.Is(err, keydomain.ErrKeyMissing):
			replaces = false
		case errors.Is(err, keydomain.ErrKeyRefused), errors.Is(err, keydomain.ErrKeyInvalid):
			replaces, problem = false, err
		default:
			return tui.KeyChange{}, err
		}
	}
	if err := s.sessions.usesAddress(cfg); err != nil {
		return tui.KeyChange{Answer: agentdomain.Notice{Text: err.Error(), Own: conversation.OwnWords(err)}}, nil
	}
	key := typedProviderKey(writer, s.src, config)
	if isServer(cfg) {
		key.Checks = "checking with one short test message to " + cfg.Model
	}
	key.Problem = problem
	key.Save = func(ctx context.Context, value string) error {
		latest, err := config()
		if err != nil {
			return err
		}
		return storeTypedKey(ctx, latest, value)
	}
	s.sessions.onlyAtItsAddress(&key, config)
	then, withNew := s.sessions.newKeyCounts(cfg, writer)
	return tui.KeyChange{Key: &key, Replaces: replaces, Then: then, WithNew: withNew}, nil
}

func (s uiSettings) SaveProvider(ctx context.Context, name string) (tui.ProviderSaved, error) {
	plan, err := s.withProvider(name)
	if err != nil {
		return tui.ProviderSaved{}, err
	}
	next := plan.next
	asked, err := s.keyToAsk(ctx, name, next)
	if err != nil {
		return tui.ProviderSaved{}, err
	}
	if asked != nil {
		return *asked, nil
	}
	untested, model, err := untestedOn(ctx, s.src, next, func() error {
		s.sessions.tookTable(name)
		return nil
	})
	if err != nil {
		return tui.ProviderSaved{}, err
	}
	if untested != nil {
		return tui.ProviderSaved{Test: untested, TestModel: model}, nil
	}
	readPlan := wiringOf(next).readPlan
	if readPlan != nil {
		if err := readPlan(ctx, next); err != nil {
			return tui.ProviderSaved{}, fmt.Errorf("%w; nothing was written", err)
		}
	}
	if _, err := s.set(ctx, configs.ProviderNameKey, name); err != nil {
		return tui.ProviderSaved{}, err
	}
	differs, changed := s.sessions.wayDiffers(next)
	cameBack := s.sessions.waitsFor(ctx, next, differs)
	s.sessions.markPicked(wayOf(next))
	saved := tui.ProviderSaved{Named: true, Plan: wiringOf(next).plan, WayChanged: differs, Changed: changed, Waits: plan.waits, OnlyNew: plan.fromFile}
	err = s.fitsModel(ctx, plan, &saved)
	if cameBack {
		err = errors.Join(err, s.sessions.keepsModelOn(next))
	}
	return saved, err
}

func (s uiSettings) fitsModel(ctx context.Context, plan providerPlan, saved *tui.ProviderSaved) error {
	name, next := plan.next.Provider, plan.next
	if name != plan.now.Provider && onPlan(next) && !wiringOf(next).inPlan(next.Model) {
		first := firstModel(next)
		if _, err := s.set(ctx, modelKey, first.ID); err != nil {
			*saved = tui.ProviderSaved{Named: true}
			return fmt.Errorf("the provider is now %s, but the model can't be set to %s: %w", providerLabel(name), first.ID, err)
		}
		saved.FirstModel = first
		return nil
	}
	saved.Model, saved.ServersModel = next.Model, isServer(next)
	keeps := func(model string) bool { return model == "" || !isServer(next) && wiringOf(next).takes(model) }
	if name != plan.fileProvider && !keeps(plan.fileModel) {
		if _, err := s.unset(ctx, modelKey); err != nil {
			return fmt.Errorf("the provider is now %s, but the saved model is still one of %s: %w", providerLabel(name), providerLabel(plan.fileProvider), err)
		}
		saved.ModelDropped = true
	}
	if name != plan.now.Provider && !keeps(plan.now.User.Model) {
		s.sessions.allowlist.own.dropsModel()
		saved.ModelDropped = true
	}
	return nil
}

func (s uiSettings) keyToAsk(ctx context.Context, name string, next configs.Config) (*tui.ProviderSaved, error) {
	_, err := newKeySources(next).selected(ctx)
	switch {
	case err == nil:
		return nil, nil
	case signInWayOf(next, s.src) != nil && (onPlan(next) || errors.Is(err, keydomain.ErrKeyMissing)):
		return &tui.ProviderSaved{Connect: true}, nil
	}
	config := func() (configs.Config, error) {
		plan, err := s.withProvider(name)
		return plan.next, err
	}
	key, err := keyInPlaceOf(err, next, s.src, config)
	if err != nil {
		return nil, err
	}
	if err := s.sessions.usesAddress(next); err != nil {
		return nil, err
	}
	s.sessions.onlyAtItsAddress(key, config)
	return &tui.ProviderSaved{Key: key}, nil
}

func keyInPlaceOf(problem error, cfg configs.Config, src configs.Sources, config func() (configs.Config, error)) (*tui.ProviderKey, error) {
	missing := errors.Is(problem, keydomain.ErrKeyMissing)
	if !missing && !errors.Is(problem, keydomain.ErrKeyRefused) && !errors.Is(problem, keydomain.ErrKeyInvalid) {
		return nil, fmt.Errorf("%w; nothing was written", problem)
	}
	writer, err := newKeySources(withoutPlan(cfg)).writer()
	switch {
	case err != nil && missing:
		return nil, fmt.Errorf("%s's API key comes only from $%s: set it and start Zest again", providerLabel(cfg.Provider), cfg.APIKeyEnv)
	case err != nil:
		return nil, fmt.Errorf("%w: correct it and start Zest again", problem)
	}
	key := typedProviderKey(writer, src, config)
	if !missing {
		key.Problem = problem
	}
	return &key, nil
}

func (s uiSettings) Connection(ctx context.Context, name string) (*tui.SignIn, string, error) {
	plan, err := s.withProvider(name)
	if err != nil {
		return nil, "", err
	}
	next := plan.next
	next.OtherKeyEnvs = keyVariablesOfBoth(s.sessions.config(), next)
	way := signInWayOf(next, s.src)
	if way == nil {
		return nil, "", nil
	}
	s.sessions.signsInAtItsAddress(way, savedConfig(s.src, name))
	if store, err := newKeySources(withoutPlan(next)).selected(ctx); err == nil {
		return way, store.Describe(), nil
	}
	return way, "", nil
}

func firstModel(cfg configs.Config) tui.ModelChoice {
	models := uiModels(cfg)
	at := slices.IndexFunc(models, func(c tui.ModelChoice) bool { return onPlan(cfg) && c.ID == planModel(cfg) })
	return models[max(at, 0)]
}

func uiProviders(cfg configs.Config) []tui.ProviderChoice {
	names := providerNames(cfg)
	choices := make([]tui.ProviderChoice, 0, len(names))
	for _, name := range names {
		_, builtIn := providerWirings[name]
		choices = append(choices, tui.ProviderChoice{Name: name, Label: providerLabel(name), Server: !builtIn})
	}
	return choices
}
