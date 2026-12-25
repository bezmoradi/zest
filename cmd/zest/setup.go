package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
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
)

const (
	modelKey        = "model.id"
	themeKey        = "ui.theme"
	verbosityKey    = "ui.verbosity"
	shellKey        = "shell.executable"
	exploreModelKey = "explore.model"
	notifyKey       = "ui.notify"
	webKey          = "web.enabled"
	setupDone       = "Setup is done."
	setupSettings   = "Change these later with /settings."
	keyFileName     = "the key file"
	keychainName    = "the system keychain"
)

func newSetupCommand(stderr io.Writer, exitCode *int, load configLoader, sources func() configs.Sources) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Set up the provider, API key or sign-in, and model for an editor",
		Long:  "zest acp setup is the sign-in an editor runs in a terminal. It opens Zest's\nwelcome screen, which asks for the provider, its API key (hidden) or, with\nOpenAI and OpenRouter, a sign-in in your browser, and the model, and writes\neach answer you change. Enter keeps what is set now.\nCtrl+C stops it; what it already wrote stays. /settings in a zest session\nchanges the rest.",
		Args:  exactArgs(0, "zest acp setup takes no arguments: it asks its questions on a terminal"),
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			cfg, err := load()
			if err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			tty, err := openTerminal("zest acp setup asks its questions on a terminal", "")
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
			return printSavedWarnings(stderr, newSanitizer(), sources(), modelKey)
		},
	}
}

func offerSetup(ctx context.Context, configFile string, cfg configs.Config, modelMissing bool, in, out *os.File) (configs.Config, *tui.Welcomed, int, error) {
	sources := newKeySources(cfg)
	if !modelMissing {
		if _, err := sources.writer(); err != nil {
			return cfg, nil, agentdomain.ExitSuccess, nil
		}
		if _, err := sources.selectStore(ctx, cfg); !errors.Is(err, keydomain.ErrKeyMissing) {
			return cfg, nil, agentdomain.ExitSuccess, nil
		}
	}
	welcomed, code, err := runWelcome(ctx, cfg, configSources(configFile), in, out, setupSettings)
	if err != nil {
		return cfg, nil, code, err
	}
	fresh, err := loadConfig(configFile)
	if err != nil {
		return cfg, nil, agentdomain.ExitUsage, err
	}
	return fresh, welcomed, agentdomain.ExitSuccess, nil
}

func runWelcome(ctx context.Context, cfg configs.Config, src configs.Sources, in, out *os.File, closing string) (*tui.Welcomed, int, error) {
	theme, err := themeAtStart(cfg)
	if err != nil {
		return nil, agentdomain.ExitUsage, err
	}
	providers, err := welcomeProviders(ctx, cfg, src)
	if err != nil {
		return nil, agentdomain.ExitUsage, err
	}
	welcomeConfig := tui.WelcomeConfig{
		In:        in,
		Out:       out,
		Sanitizer: newSanitizer(),
		Theme:     theme,
		Providers: providers,
		Provider:  cfg.Provider,
		SaveProvider: func(ctx context.Context, name string) error {
			return saveWelcomeProvider(ctx, src, name)
		},
		SaveModel: func(ctx context.Context, id string) error {
			_, err := configs.SetValue(ctx, src, modelKey, id)
			return err
		},
		Closing: closing,
	}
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

func welcomeProviders(ctx context.Context, cfg configs.Config, src configs.Sources) ([]tui.WelcomeProvider, error) {
	var providers []tui.WelcomeProvider
	for _, choice := range uiProviders() {
		pc := cfg
		if choice.Name != cfg.Provider {
			other := cfg
			if !providerWirings[choice.Name].has(other.User.Model) {
				other.User.Model = ""
			}
			var err error
			if pc, err = other.WithProvider(src, choice.Name); err != nil {
				providers = append(providers, tui.WelcomeProvider{Name: choice.Name, Label: choice.Label, LoadModels: func(context.Context) ([]tui.ModelChoice, error) { return nil, err }})
				continue
			}
		}
		keyed := withoutPlan(pc)
		if onPlan(pc) && !wiringOf(keyed).has(keyed.Model) {
			keyed.Model = responses.OpenAI.DefaultModel
		}
		var load func(ctx context.Context) ([]tui.ModelChoice, error)
		if installed := providerWirings[choice.Name].installed; installed != nil {
			load = func(ctx context.Context) ([]tui.ModelChoice, error) {
				if err := installed(ctx, pc); err != nil {
					return nil, err
				}
				return welcomeModels(pc), nil
			}
		}
		providers = append(providers, tui.WelcomeProvider{
			LoadModels: load,
			Name:       choice.Name,
			Label:      choice.Label,
			Key:        welcomeKey(ctx, pc, src),
			SignIn:     signInWayOf(pc, src),
			Models:     welcomeModels(keyed),
			Model:      keyed.Model,
			Defaults:   welcomeDefaults(pc),
		})
	}
	slices.SortStableFunc(providers, func(a, b tui.WelcomeProvider) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return providers, nil
}

func welcomeModels(cfg configs.Config) []tui.ModelChoice {
	models := uiModels(cfg)
	if cfg.Model == "" || slices.ContainsFunc(models, func(c tui.ModelChoice) bool { return c.ID == cfg.Model }) {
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
	if cfg.User.Model == "" || wiringOf(cfg).has(cfg.User.Model) {
		return nil
	}
	_, err = configs.UnsetValue(ctx, src, modelKey)
	return err
}

func welcomeKey(ctx context.Context, cfg configs.Config, src configs.Sources) tui.ProviderKey {
	sources := newKeySources(withoutPlan(cfg))
	if !sources.needed {
		return tui.ProviderKey{}
	}
	var key tui.ProviderKey
	if store, err := sources.selectStore(ctx, cfg); err == nil {
		key.From = store.Describe()
	}
	writer, err := sources.writer()
	if err != nil {
		key.Problem = err.Error()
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
	key.Valid = func(value string) error {
		_, err := keydomain.NewKey(value)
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
		k, err := keydomain.NewKey(value)
		if err != nil {
			return err
		}
		writer, err := newKeySources(cfg).writer()
		if err != nil {
			return err
		}
		if err := writer.Save(ctx, k); err != nil {
			return err
		}
		return leavePlan(ctx, src, cfg)
	}
	return key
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
	ctx, cancel := context.WithTimeout(ctx, modelListTimeout)
	defer cancel()
	err = provider.ChecksKey(ctx)
	switch {
	case errors.Is(err, conversation.ErrKeyRejected):
		if why, said := strings.CutPrefix(err.Error(), conversation.ErrKeyRejected.Error()+": "); said {
			return fmt.Errorf("%w: %s", tui.ErrKeyRejected, why)
		}
		return tui.ErrKeyRejected
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("the provider didn't answer in time")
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
		models = append(models, tui.ModelChoice{ID: c.ID, Name: c.Name, About: c.Strength})
	}
	if wiring.installed == nil {
		slices.SortStableFunc(models, func(a, b tui.ModelChoice) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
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

func (s uiSettings) Warnings(key string) (wrong, foreign string) {
	return savedWarnings(s.src, key)
}

func (s uiSettings) Limit() (string, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return "", err
	}
	return configs.FormatUSD(cfg.MaxRunCostMicroUSD), nil
}

func (s uiSettings) SaveLimit(ctx context.Context, dollars string) error {
	change, err := configs.SetValue(ctx, s.src, configs.RunCostKey, dollars)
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
		_, err = configs.UnsetValue(ctx, s.src, key)
	} else {
		_, err = configs.SetValue(ctx, s.src, key, level)
	}
	if err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.Effort = level })
	return nil
}

func (s uiSettings) SaveTheme(ctx context.Context, name string) error {
	_, err := configs.SetValue(ctx, s.src, themeKey, name)
	return err
}

func (s uiSettings) SaveVerbosity(ctx context.Context, level string) error {
	_, err := configs.SetValue(ctx, s.src, verbosityKey, level)
	return err
}

func (s uiSettings) SaveNotify(ctx context.Context, setting string) error {
	_, err := configs.SetValue(ctx, s.src, notifyKey, setting)
	return err
}

func (s uiSettings) Web() (bool, error) {
	cfg, err := loadConfig(s.src.File)
	return cfg.Web, err
}

func (s uiSettings) saveSwitch(ctx context.Context, key string, on bool, use func(*configs.Config)) error {
	if _, err := configs.SetValue(ctx, s.src, key, strconv.FormatBool(on)); err != nil {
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
	settable := configs.SettableKeys(s.src)
	var keys []tui.ConfigKey
	add := func(from configs.Config, providersOwn bool) {
		for _, setting := range from.Settings() {
			if setting.Key != configs.ProviderNameKey && strings.HasPrefix(setting.Key, "provider.") != providersOwn || !slices.Contains(settable, setting.Key) {
				continue
			}
			keys = append(keys, tui.ConfigKey{Key: setting.Key, Value: editableValue(setting.Value), Note: setting.Note})
		}
	}
	add(cfg, false)
	add(running, true)
	return append(keys, tui.ConfigKey{Key: configs.TelemetryHeadersKey, Value: strings.Join(cfg.Telemetry.HeaderNames(), ", ")}), nil
}

func (s uiSettings) KeyChoices(key string) []string {
	return configs.KeyChoices(s.src, key)
}

func editableValue(value string) string {
	if unquoted, err := strconv.Unquote(value); err == nil {
		return unquoted
	}
	return value
}

func (s uiSettings) SetKey(ctx context.Context, key, value string) (string, error) {
	paths, err := configs.Locate(s.src)
	if err != nil {
		return "", err
	}
	if err := valueWorks(ctx, paths, key, value); err != nil {
		return "", err
	}
	change, err := configs.SetValue(ctx, s.src, key, value)
	if err != nil {
		return "", err
	}
	return change.Literal, nil
}

func (s uiSettings) UnsetKey(ctx context.Context, key string) (bool, error) {
	change, err := configs.UnsetValue(ctx, s.src, key)
	return change.Wrote, err
}

func (s uiSettings) UseKey(key string) (tui.InUse, error) {
	return s.sessions.reload.useKey(key)
}

func (s uiSettings) ListEntries(key string) ([]string, error) {
	return configs.ListEntries(s.src, key)
}

func (s uiSettings) AddEntry(ctx context.Context, key, value string) (string, string, error) {
	change, err := configs.AddListEntry(ctx, s.src, key, value)
	return change.Entry, change.Warning, err
}

func (s uiSettings) RemoveEntry(ctx context.Context, key, which string) (string, error) {
	change, err := configs.RemoveListEntry(ctx, s.src, key, which)
	return change.Entry, err
}

func (s uiSettings) SaveWeb(ctx context.Context, on bool) error {
	if _, err := configs.SetValue(ctx, s.src, webKey, strconv.FormatBool(on)); err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.Web = on })
	return nil
}

func (s uiSettings) withProvider(name string) (now, next configs.Config, err error) {
	now, err = loadConfig(s.src.File)
	if err != nil {
		return now, next, err
	}
	if _, ok := providerWirings[name]; !ok {
		return now, next, fmt.Errorf("%q isn't a provider this Zest has", name)
	}
	next, err = now.WithProvider(s.src, name)
	if err != nil || name == now.Provider {
		return now, next, err
	}
	if err := startableAfter(configs.ProviderNameKey, true, next); err != nil {
		return now, next, fmt.Errorf("%w; nothing was written", err)
	}
	return now, next, nil
}

func (s uiSettings) KeyMarks(ctx context.Context) (map[string]string, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return nil, err
	}
	marks := map[string]string{}
	for name := range providerWirings {
		next, err := cfg.WithProvider(s.src, name)
		if err != nil {
			marks[name] = "not usable"
			continue
		}
		if !providerWirings[name].needsKey() {
			marks[name] = "needs no key"
			continue
		}
		if next.KeySource == keychainSource {
			continue
		}
		sources := newKeySources(next)
		_, err = sources.selected(ctx)
		switch {
		case onPlan(next) && err == nil:
			marks[name] = responses.PlanName
		case onPlan(next):
			marks[name] = "signed out of ChatGPT"
		case errors.Is(err, keydomain.ErrKeyMissing):
			marks[name] = "no API key"
		case err != nil:
			marks[name] = "no usable API key"
		}
	}
	return marks, nil
}

func (s uiSettings) SaveProvider(ctx context.Context, name string) (tui.ProviderSaved, error) {
	now, next, err := s.withProvider(name)
	if err != nil {
		return tui.ProviderSaved{}, err
	}
	asked, err := s.keyToAsk(ctx, name, next)
	if err != nil {
		return tui.ProviderSaved{}, err
	}
	if asked != nil {
		return *asked, nil
	}
	if installed := wiringOf(next).installed; installed != nil {
		if err := installed(ctx, next); err != nil {
			return tui.ProviderSaved{}, fmt.Errorf("%w; nothing was written", err)
		}
	}
	if _, err := configs.SetValue(ctx, s.src, configs.ProviderNameKey, name); err != nil {
		return tui.ProviderSaved{}, err
	}
	s.sessions.markProvider(name)
	if next.Model == "" || (next.Provider != now.Provider && wiringOf(next).installed != nil && !wiringOf(next).has(next.Model)) {
		first := firstModel(next)
		if _, err := configs.SetValue(ctx, s.src, modelKey, first.ID); err != nil {
			return tui.ProviderSaved{Named: true}, fmt.Errorf("provider.name is now %s, but model.id can't be set to %s: %w", name, first.ID, err)
		}
		return tui.ProviderSaved{Named: true, FirstModel: first, Plan: wiringOf(next).plan, WayChanged: s.sessions.wayDiffers(next)}, nil
	}
	saved := tui.ProviderSaved{Named: true, Model: next.Model, Plan: wiringOf(next).plan, WayChanged: s.sessions.wayDiffers(next)}
	if name == now.Provider || now.User.Model == "" || wiringOf(next).has(now.User.Model) {
		return saved, nil
	}
	if _, err := configs.UnsetValue(ctx, s.src, modelKey); err != nil {
		return saved, fmt.Errorf("provider.name is now %s, but model.id still names a model of %s: %w", name, providerLabel(now.Provider), err)
	}
	saved.ModelDropped = true
	return saved, nil
}

func (s uiSettings) keyToAsk(ctx context.Context, name string, next configs.Config) (*tui.ProviderSaved, error) {
	_, err := newKeySources(next).selected(ctx)
	switch {
	case err == nil:
		return nil, nil
	case signInWayOf(next, s.src) != nil && (onPlan(next) || errors.Is(err, keydomain.ErrKeyMissing)):
		return &tui.ProviderSaved{Connect: true}, nil
	}
	key, err := keyInPlaceOf(err, next, s.src, func() (configs.Config, error) {
		_, latest, err := s.withProvider(name)
		return latest, err
	})
	if err != nil {
		return nil, err
	}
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
		key.Problem = problem.Error()
	}
	return &key, nil
}

func (s uiSettings) Connection(ctx context.Context, name string) (*tui.SignIn, string, error) {
	_, next, err := s.withProvider(name)
	if err != nil {
		return nil, "", err
	}
	way := signInWayOf(next, s.src)
	if way == nil {
		return nil, "", nil
	}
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

func uiProviders() []tui.ProviderChoice {
	choices := make([]tui.ProviderChoice, 0, len(providerWirings))
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		choices = append(choices, tui.ProviderChoice{Name: name, Label: providerWirings[name].label})
	}
	return choices
}
