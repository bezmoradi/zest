package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	"github.com/bezmoradi/zest/internal/adapters/keys/keychain"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
	keyservices "github.com/bezmoradi/zest/internal/core/keys/services"
)

const (
	modelKey        = "model.id"
	costKey         = "agent.max_run_cost_usd"
	themeKey        = "ui.theme"
	shellKey        = "shell.executable"
	exploreModelKey = "explore.model"
	notifyKey       = "ui.notify"
	providerKey     = "provider.name"
	webKey          = "web.enabled"
	setupNoTTY      = "zest acp setup asks its questions on a terminal, and there is none here; run it in a terminal"
	setupDone       = "Setup is done."
	setupSettings   = "Change these later with /settings."
	keyFileName     = "the key file"
	keychainName    = "the system keychain"
)

func newSetupCommand(exitCode *int, load configLoader, sources func() configs.Sources) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Set up the provider, API key and model for an editor",
		Long:  "zest acp setup is the sign-in an editor runs in a terminal. It opens Zest's\nwelcome screen, which asks for the provider, its API key (hidden) and the\nmodel, and writes each answer you change. Enter keeps what is set now.\nCtrl+C stops it; what it already wrote stays. /settings in a zest session\nchanges the rest.",
		Args:  exactArgs(0, "zest acp setup takes no arguments: it asks its questions on a terminal"),
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			cfg, err := load()
			if err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
			if err != nil {
				*exitCode = agentdomain.ExitUsage
				return usageError{setupNoTTY}
			}
			defer func() {
				if cerr := tty.Close(); cerr != nil {
					*exitCode = agentdomain.ExitError
					err = errors.Join(err, fmt.Errorf("closing the terminal: %w", cerr))
				}
			}()
			_, *exitCode, err = runWelcome(cmd.Context(), cfg, sources(), tty, tty, setupDone)
			return err
		},
	}
}

func offerSetup(ctx context.Context, configFile string, cfg configs.Config, in, out *os.File) (configs.Config, *tui.Welcomed, int, error) {
	sources := newKeySources(cfg)
	if _, err := keyservices.Writer(sources.configured, sources.writers()); err != nil {
		return cfg, nil, agentdomain.ExitSuccess, nil
	}
	if _, err := sources.selectStore(ctx, cfg); !errors.Is(err, keydomain.ErrKeyMissing) {
		return cfg, nil, agentdomain.ExitSuccess, nil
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
	theme, err := loadTheme(newThemeFiles(cfg.Paths), cfg.Theme)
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
			if !modelOfProvider(choice.Name, other.User.Model) {
				other.User.Model = ""
			}
			var err error
			if pc, err = other.WithProvider(src, choice.Name); err != nil {
				return nil, err
			}
		}
		providers = append(providers, tui.WelcomeProvider{
			Name:     choice.Name,
			Label:    choice.Label,
			Key:      welcomeKey(ctx, pc),
			Models:   uiModels(pc),
			Model:    pc.Model,
			Defaults: welcomeDefaults(pc),
		})
	}
	slices.SortStableFunc(providers, func(a, b tui.WelcomeProvider) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return providers, nil
}

func saveWelcomeProvider(ctx context.Context, src configs.Sources, name string) error {
	if _, err := configs.SetValue(ctx, src, providerKey, name); err != nil {
		return err
	}
	cfg, err := configs.Load(src)
	if err != nil {
		return err
	}
	if cfg.User.Model == "" || modelOfProvider(name, cfg.User.Model) {
		return nil
	}
	_, err = configs.UnsetValue(ctx, src, modelKey)
	return err
}

func welcomeKey(ctx context.Context, cfg configs.Config) tui.WelcomeKey {
	sources := newKeySources(cfg)
	var key tui.WelcomeKey
	if store, err := sources.selectStore(ctx, cfg); err == nil {
		key.From = store.Describe()
	}
	writer, err := keyservices.Writer(sources.configured, sources.writers())
	if err != nil {
		key.Problem = err.Error()
		return key
	}
	key.Where = keyFileName
	if writer.Source() == keychainSource {
		key.Where = keychainName
	}
	key.Valid = func(value string) error {
		_, err := keydomain.NewKey(value)
		return err
	}
	key.Check = func(ctx context.Context, value string) error {
		return checkTypedKey(ctx, cfg, value)
	}
	key.Save = func(value string) error {
		k, err := keydomain.NewKey(value)
		if err != nil {
			return err
		}
		return writer.Save(ctx, k)
	}
	return key
}

func checkTypedKey(ctx context.Context, cfg configs.Config, value string) error {
	k, err := keydomain.NewKey(value)
	if err != nil {
		return err
	}
	provider, err := buildProvider(cfg, typedKey{key: k}, nil, nil, nil, false)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, modelListTimeout)
	defer cancel()
	err = provider.ChecksKey(ctx)
	switch {
	case errors.Is(err, conversation.ErrKeyRejected):
		return fmt.Errorf("%w: %w", tui.ErrKeyRejected, err)
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("the model list request timed out")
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
	return "the key typed on the welcome screen"
}

func (t typedKey) Load(context.Context) (keydomain.Key, error) {
	return t.key, nil
}

func uiModels(cfg configs.Config) []tui.ModelChoice {
	wiring, ok := providerWirings[cfg.Provider]
	if !ok || wiring.models == nil {
		return nil
	}
	var models []tui.ModelChoice
	for _, c := range wiring.models() {
		models = append(models, tui.ModelChoice{ID: c.id, Name: c.name, About: c.strength, Rates: c.rates})
	}
	slices.SortStableFunc(models, func(a, b tui.ModelChoice) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return models
}

func modelDisplayName(id string) string {
	for _, w := range providerWirings {
		for _, c := range w.models() {
			if c.id == id {
				return strings.TrimPrefix(c.name, tui.VendorPrefix)
			}
		}
	}
	return id
}

func welcomeDefaults(cfg configs.Config) string {
	limit := "No spending limit"
	if cfg.MaxRunCostMicroUSD > 0 {
		limit = "Spending limit $" + configs.FormatUSD(cfg.MaxRunCostMicroUSD) + " per run"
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

func (s uiSettings) Problem() error {
	_, err := loadConfig(s.src.File)
	return err
}

func (s uiSettings) Limit() (string, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return "", err
	}
	return configs.FormatUSD(cfg.MaxRunCostMicroUSD), nil
}

func (s uiSettings) SaveLimit(ctx context.Context, dollars string) error {
	change, err := configs.SetValue(ctx, s.src, costKey, dollars)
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
	_, err := configs.SetValue(ctx, s.src, "ui.verbosity", level)
	return err
}

func (s uiSettings) SaveNotify(ctx context.Context, setting string) error {
	_, err := configs.SetValue(ctx, s.src, notifyKey, setting)
	return err
}

func (s uiSettings) Web() (bool, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return false, err
	}
	return cfg.Web, nil
}

func (s uiSettings) SaveBuilder(ctx context.Context, on bool) error {
	if _, err := configs.SetValue(ctx, s.src, configs.BuilderKey, strconv.FormatBool(on)); err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.Builder = on })
	return nil
}

func (s uiSettings) SavedAutopilot() (bool, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return false, err
	}
	return cfg.Autopilot, nil
}

func (s uiSettings) SaveAutopilot(ctx context.Context, on bool) error {
	if _, err := configs.SetValue(ctx, s.src, configs.AutopilotKey, strconv.FormatBool(on)); err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.Autopilot = on })
	return nil
}

func (s uiSettings) StartAutopilot(on bool) {
	s.sessions.startAutopilot(on)
}

func (s uiSettings) SavedReadOnly() (bool, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return false, err
	}
	return cfg.ReadOnly, nil
}

func (s uiSettings) SaveReadOnly(ctx context.Context, on bool) error {
	if _, err := configs.SetValue(ctx, s.src, configs.ReadOnlyKey, strconv.FormatBool(on)); err != nil {
		return err
	}
	s.sessions.useSaved(func(cfg *configs.Config) { cfg.ReadOnly = on })
	return nil
}

func (s uiSettings) StartReadOnly(on bool) {
	s.sessions.startReadOnly(on)
}

func (s uiSettings) ConfigKeys() ([]tui.ConfigKey, error) {
	keys := configs.SettableKeys(s.src)
	out := make([]tui.ConfigKey, 0, len(keys))
	for _, key := range keys {
		setting, err := configs.GetValue(s.src, key)
		if err != nil {
			return nil, err
		}
		out = append(out, tui.ConfigKey{Key: key, Value: setting.Value, Note: setting.Note, Edit: editableValue(setting.Value), Choices: configs.KeyChoices(s.src, key)})
	}
	return out, nil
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

func (s uiSettings) SaveProvider(ctx context.Context, name string) (bool, error) {
	cfg, err := loadConfig(s.src.File)
	if err != nil {
		return false, err
	}
	if name == cfg.Provider {
		if _, err := configs.SetValue(ctx, s.src, providerKey, name); err != nil {
			return false, err
		}
		s.sessions.markProvider(name)
		return false, nil
	}
	wiring, ok := providerWirings[name]
	if !ok {
		return false, fmt.Errorf("%q isn't a provider this Zest has", name)
	}
	switched := cfg
	switched.Provider = name
	if err := startableAfter(providerKey, true, switched); err != nil {
		return false, fmt.Errorf("%w; nothing was written", err)
	}
	facts, err := wiring.decode(cfg.User.Providers[name], os.Getenv)
	if err != nil {
		return false, err
	}
	sources := keySources{configured: facts.KeySource, file: file.New(cfg.Paths.Config, wiring.keyFile), env: env.New(facts.APIKeyEnv), keychain: keychain.New(name, facts.APIKeyEnv)}
	if _, err := keyservices.Select(ctx, facts.KeySource, sources.stores()); err != nil {
		if errors.Is(err, keydomain.ErrKeyMissing) {
			return false, missingProviderKey(name, cfg.User.Model, facts)
		}
		return false, fmt.Errorf("%w; nothing was written", err)
	}
	if _, err := configs.SetValue(ctx, s.src, providerKey, name); err != nil {
		return false, err
	}
	s.sessions.markProvider(name)
	if cfg.User.Model == "" || modelOfProvider(name, cfg.User.Model) {
		return false, nil
	}
	if _, err := configs.UnsetValue(ctx, s.src, modelKey); err != nil {
		return false, err
	}
	return true, nil
}

func missingProviderKey(name, model string, facts configs.ProviderFacts) error {
	label := providerWirings[name].label
	steps := "run zest config set " + providerKey + " " + name
	if model != "" && !modelOfProvider(name, model) {
		steps += ", then zest config unset " + modelKey
	}
	steps += ", then zest key set"
	restart := "set $" + facts.APIKeyEnv + " and start Zest again"
	switch facts.KeySource {
	case env.New("").Source():
		return fmt.Errorf("no %s API key: %s; nothing was written", label, restart)
	case file.New("", "").Source():
		return fmt.Errorf("no %s API key in its key file: %s; nothing was written", label, steps)
	case keychainSource:
		return fmt.Errorf("no %s API key in the system keychain: %s; nothing was written", label, steps)
	}
	return fmt.Errorf("no %s API key: %s, or %s; nothing was written", label, restart, steps)
}

func uiProviders() []tui.ProviderChoice {
	choices := make([]tui.ProviderChoice, 0, len(providerWirings))
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		choices = append(choices, tui.ProviderChoice{Name: name, Label: providerWirings[name].label})
	}
	return choices
}
