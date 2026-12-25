package configs

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	DefaultModel           = "claude-opus-5-6"
	DefaultProvider        = "anthropic"
	DefaultMaxOutputTokens = 64000
	DefaultShell           = "bash"
	DefaultShellTimeout    = 120 * time.Second
	DefaultMaxOutputBytes  = 65536
	DefaultCompactAtTokens = 300_000
	DefaultIsolateImage    = "docker.io/library/buildpack-deps:trixie@sha256:9ee2912b56201d736f585ef31f2ded84cd003b072c500d771d754d02c7f66dcc"
	DefaultTheme           = "default"
	NotifyAuto             = "auto"
	NotifyBell             = "bell"
	NotifyOff              = "off"
	VerbosityMinimal       = "minimal"
	VerbosityNormal        = "normal"
	VerbosityVerbose       = "verbose"
	ScopeAsk               = "ask"
	ScopeSession           = "session"
	ScopeDefault           = "default"
	MinCompactAtTokens     = 50_000
	RunnerLocal            = "local"
	RunnerContainer        = "container"
	CompactionAuto         = "auto"
	CompactionOff          = "off"
	ContextUsageAuto       = "auto"
	ContextUsageAlways     = "always"
	ContextUsageOff        = "off"
	DefaultPromptHistory   = 1000
	DefaultResumedMessages = 6
	DefaultPasteChipLines  = 3
	DefaultPasteChipChars  = 800
	DefaultReadMaxLines    = 2000
	DefaultReadLineChars   = 2000
	DefaultWatchNotice     = 2 * time.Minute
	DefaultWatchRepeat     = 10 * time.Minute
	microUSDPerUSD         = 1_000_000
	xdgConfigVariable      = "XDG_CONFIG_HOME"
	xdgStateVariable       = "XDG_STATE_HOME"
)

type ProviderSettings struct {
	Provider           string
	Model              string
	ExploreModel       string
	APIKeyEnv          string
	OtherKeyEnvs       []string
	KeySource          string
	ProviderKeySources map[string]string
	BaseURL            string
	BaseURLFrom        string
	Effort             string
	MaxRetries         int
}

type Config struct {
	ProviderSettings
	MaxOutputTokens    int
	MaxTurns           int
	MaxToolCalls       int
	MaxRunCostMicroUSD int64
	Builder            bool
	Autopilot          bool
	ReadOnly           bool
	Shell              string
	ShellRunner        string
	ShellTimeout       time.Duration
	MaxOutputBytes     int
	WatchNotice        time.Duration
	WatchRepeat        time.Duration
	ReadMaxLines       int
	ReadMaxLineChars   int
	RetentionDays      int
	Compaction         string
	CompactAtTokens    int
	IsolateImage       string
	UpdatesCheck       bool
	Web                bool
	Theme              string
	Notify             string
	SettingsScope      string
	Verbosity          string
	ContextUsage       string
	Suggestions        bool
	HighlightCode      bool
	PasteChipLines     int
	PasteChipChars     int
	PromptHistory      int
	ResumedMessages    int
	CommandsKey        string
	MCPServers         []MCPServer
	Telemetry          Telemetry
	Paths              Paths
	User               User
}

func (c Config) AutoCompaction() bool { return c.Compaction != CompactionOff }

type Paths struct {
	Config         string
	State          string
	File           string
	Home           string
	UserHome       string
	ConfigVariable string
	StateVariable  string
	StandardConfig string
}

func (p Paths) CommandsConfig() string { return Paths{Config: p.StandardConfig}.UserConfig() }

func (p Paths) Logs() string { return filepath.Join(p.State, "logs") }

func (p Paths) Sessions() string { return filepath.Join(p.State, "sessions") }

func (p Paths) Reviews() string { return filepath.Join(p.State, "reviews") }

func (p Paths) Originals() string { return filepath.Join(p.State, "originals") }

func (p Paths) Snapshots() string { return filepath.Join(p.State, "snapshots") }

func (p Paths) ExtensionState(name string) string { return filepath.Join(p.extensionStates(), name) }

func (p Paths) extensionStates() string { return filepath.Join(p.State, "extensions") }

func (p Paths) Exports() string { return filepath.Join(p.State, "exports") }

func (p Paths) Themes() string { return filepath.Join(p.Config, "themes") }

func (p Paths) Prompts() string { return filepath.Join(p.Config, "prompts") }

type ProviderFacts struct {
	APIKeyEnv   string
	KeySource   string
	BaseURL     string
	BaseURLFrom string
	Effort      string
	MaxRetries  int
	Model       string
}

type ProviderDecoder func(table map[string]any, getenv func(string) string) (ProviderFacts, error)

type Sources struct {
	Getenv        func(string) string
	File          string
	Providers     map[string]ProviderDecoder
	KeySources    func(provider string) []string
	OwnTools      []string
	CheckShortcut func(keys string) error
	Startable     func(changed string, wasLoadable bool, cfg Config) (stillWrong, refused error)
}

func Locate(src Sources) (Paths, error) {
	paths, err := resolvePaths(src.getenv(), runtime.GOOS)
	if err != nil {
		return Paths{}, err
	}
	if src.File != "" {
		file, err := filepath.Abs(src.File)
		if err != nil {
			return Paths{}, fmt.Errorf("--config %q: %w", src.File, err)
		}
		paths.File = file
	}
	return paths, nil
}

func (src Sources) getenv() func(string) string {
	if src.Getenv == nil {
		return os.Getenv
	}
	return src.Getenv
}

func Load(src Sources) (Config, error) {
	paths, err := Locate(src)
	if err != nil {
		return Config{}, err
	}
	user, err := loadUserFile(paths.UserConfig(), src.File != "")
	if err != nil {
		return Config{}, err
	}
	return settle(src, paths, user)
}

func (c Config) WithProvider(src Sources, name string) (Config, error) {
	user := c.User
	user.Provider = name
	return settle(src, c.Paths, user)
}

func settle(src Sources, paths Paths, user User) (Config, error) {
	cfg := Defaults(paths)
	cfg.User = user
	cfg.apply(user)
	if err := checkToolNames(paths.UserConfig(), user, src.OwnTools); err != nil {
		return Config{}, err
	}
	if src.CheckShortcut != nil && cfg.CommandsKey != "" {
		if err := src.CheckShortcut(cfg.CommandsKey); err != nil {
			return Config{}, userError(paths.UserConfig(), "%s can't be %q: %v", commandsKey, cfg.CommandsKey, err)
		}
	}
	if err := cfg.applyProvider(paths.UserConfig(), user, src); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func Defaults(paths Paths) Config {
	return Config{
		Model:            DefaultModel,
		Provider:         DefaultProvider,
		MaxOutputTokens:  DefaultMaxOutputTokens,
		Shell:            DefaultShell,
		ShellRunner:      RunnerLocal,
		ShellTimeout:     DefaultShellTimeout,
		MaxOutputBytes:   DefaultMaxOutputBytes,
		Compaction:       CompactionAuto,
		CompactAtTokens:  DefaultCompactAtTokens,
		IsolateImage:     DefaultIsolateImage,
		UpdatesCheck:     true,
		Web:              true,
		Theme:            DefaultTheme,
		Notify:           NotifyAuto,
		SettingsScope:    ScopeAsk,
		Verbosity:        VerbosityMinimal,
		WatchNotice:      DefaultWatchNotice,
		WatchRepeat:      DefaultWatchRepeat,
		ReadMaxLines:     DefaultReadMaxLines,
		ReadMaxLineChars: DefaultReadLineChars,
		ContextUsage:     ContextUsageAuto,
		Suggestions:      true,
		HighlightCode:    true,
		PasteChipLines:   DefaultPasteChipLines,
		PasteChipChars:   DefaultPasteChipChars,
		PromptHistory:    DefaultPromptHistory,
		ResumedMessages:  DefaultResumedMessages,
		Paths:            paths,
	}
}

func (c *Config) apply(u User) {
	setString(&c.Model, u.Model)
	setString(&c.ExploreModel, u.ExploreModel)
	setInt(&c.MaxOutputTokens, u.MaxOutputTokens)
	setString(&c.Provider, u.Provider)
	setInt(&c.MaxTurns, u.MaxTurns)
	setInt(&c.MaxToolCalls, u.MaxToolCalls)
	if u.MaxRunCostMicroUSD != nil {
		c.MaxRunCostMicroUSD = *u.MaxRunCostMicroUSD
	}
	setBool(&c.Builder, u.Builder)
	setBool(&c.Autopilot, u.Autopilot)
	setBool(&c.ReadOnly, u.ReadOnly)
	setString(&c.Shell, u.Shell)
	setString(&c.ShellRunner, u.ShellRunner)
	if u.ShellTimeout != 0 {
		c.ShellTimeout = u.ShellTimeout
	}
	setInt(&c.MaxOutputBytes, u.MaxOutputBytes)
	setString(&c.Compaction, u.Compaction)
	setInt(&c.CompactAtTokens, u.CompactAtTokens)
	setInt(&c.RetentionDays, u.RetentionDays)
	setString(&c.IsolateImage, u.IsolateImage)
	setBool(&c.UpdatesCheck, u.UpdatesCheck)
	setBool(&c.Web, u.Web)
	setString(&c.Theme, u.Theme)
	setString(&c.Notify, u.Notify)
	setString(&c.SettingsScope, u.SettingsScope)
	setString(&c.Verbosity, u.Verbosity)
	if u.WatchNotice != 0 {
		c.WatchNotice = u.WatchNotice
	}
	if u.WatchRepeat != 0 {
		c.WatchRepeat = u.WatchRepeat
	}
	setInt(&c.ReadMaxLines, u.ReadMaxLines)
	setInt(&c.ReadMaxLineChars, u.ReadMaxLineChars)
	setString(&c.ContextUsage, u.ContextUsage)
	setBool(&c.Suggestions, u.Suggestions)
	setBool(&c.HighlightCode, u.HighlightCode)
	setInt(&c.PasteChipLines, u.PasteChipLines)
	setInt(&c.PasteChipChars, u.PasteChipChars)
	setCount(&c.PromptHistory, u.PromptHistory)
	setCount(&c.ResumedMessages, u.ResumedMessages)
	setString(&c.CommandsKey, u.CommandsKey)
	c.MCPServers = u.MCPServers
	c.Telemetry = u.Telemetry
}

func (c *Config) applyProvider(path string, u User, src Sources) error {
	names := make([]string, 0, len(src.Providers))
	for name := range src.Providers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range sortedKeys(u.Providers) {
		if _, ok := src.Providers[name]; !ok {
			return userError(path, "unknown table [provider.%s]: this Zest has no provider named %q%s", name, name, knownList(name, names))
		}
	}
	decode, ok := src.Providers[c.Provider]
	if !ok {
		return userError(path, "provider.name %q is not a provider this Zest has%s", c.Provider, knownList(c.Provider, names))
	}
	c.ProviderKeySources = make(map[string]string, len(u.Providers)+1)
	for _, name := range sortedKeys(u.Providers) {
		if name == c.Provider {
			continue
		}
		if err := checkKeySourceKind(path, name, u.Providers[name], src); err != nil {
			return err
		}
		other, err := src.Providers[name](u.Providers[name], src.getenv())
		if err != nil {
			return providerError(path, err)
		}
		if err := checkKeySource(path, name, other, src); err != nil {
			return err
		}
		c.OtherKeyEnvs = append(c.OtherKeyEnvs, other.APIKeyEnv)
		c.ProviderKeySources[name] = other.KeySource
	}
	if err := checkKeySourceKind(path, c.Provider, u.Providers[c.Provider], src); err != nil {
		return err
	}
	facts, err := decode(u.Providers[c.Provider], src.getenv())
	if err != nil {
		return providerError(path, err)
	}
	if err := checkKeySource(path, c.Provider, facts, src); err != nil {
		return err
	}
	c.APIKeyEnv = facts.APIKeyEnv
	c.KeySource = facts.KeySource
	c.ProviderKeySources[c.Provider] = facts.KeySource
	c.BaseURL = facts.BaseURL
	c.BaseURLFrom = facts.BaseURLFrom
	c.Effort = facts.Effort
	c.MaxRetries = facts.MaxRetries
	if u.Model == "" {
		c.Model = facts.Model
	}
	return nil
}

func providerError(path string, err error) error {
	if envErr, ok := errors.AsType[*EnvironmentError](err); ok {
		return envErr
	}
	return userError(path, "%v", err)
}

func checkKeySourceKind(path, provider string, table map[string]any, src Sources) error {
	raw, ok := table["key_source"]
	if !ok || src.KeySources == nil {
		return nil
	}
	source, isString := raw.(string)
	switch {
	case !isString:
		return userError(path, "provider.%s.key_source %s", provider, notText(raw, src.KeySources(provider)))
	case source == "":
		return userError(path, "provider.%s.key_source must be %s, got %q", provider, orList(src.KeySources(provider)), source)
	}
	return nil
}

func checkKeySource(path, provider string, facts ProviderFacts, src Sources) error {
	if facts.KeySource != "" && src.KeySources != nil && !slices.Contains(src.KeySources(provider), facts.KeySource) {
		return userError(path, "provider.%s.key_source must be %s, got %q", provider, orList(src.KeySources(provider)), facts.KeySource)
	}
	return nil
}

func knownList(name string, names []string) string {
	for _, n := range names {
		if strings.EqualFold(n, name) {
			return fmt.Sprintf("; names are case-sensitive: did you mean %q?", n)
		}
	}
	return "; it has " + cmp.Or(conversation.JoinAnd(goQuoted(names)), "none")
}

func setString(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

func setInt(dst *int, v int) {
	if v != 0 {
		*dst = v
	}
}

func setBool(dst *bool, v *bool) {
	if v != nil {
		*dst = *v
	}
}

func setCount(dst *int, v *int) {
	if v != nil {
		*dst = *v
	}
}

func resolvePaths(getenv func(string) string, goos string) (Paths, error) {
	userHome := getenv("HOME")
	if userHome == "" {
		return Paths{}, errors.New("HOME is not set: Zest needs your home folder to find its own files and to guard your home dot-files")
	}
	paths := standardPaths(getenv, goos, userHome)
	if home := getenv("ZEST_HOME"); home != "" {
		if !filepath.IsAbs(home) {
			return Paths{}, fmt.Errorf("ZEST_HOME must be an absolute path, got %q", home)
		}
		return Paths{Config: home, State: home, Home: home, UserHome: userHome, StandardConfig: paths.StandardConfig}, nil
	}
	return paths, nil
}

func standardPaths(getenv func(string) string, goos, userHome string) Paths {
	paths := Paths{UserHome: userHome}
	paths.Config, paths.ConfigVariable = xdgDir(getenv, xdgConfigVariable)
	paths.State, paths.StateVariable = xdgDir(getenv, xdgStateVariable)
	defaultConfig, defaultState := filepath.Join(userHome, ".config", "zest"), filepath.Join(userHome, ".local", "state", "zest")
	if goos == "darwin" {
		defaultConfig = filepath.Join(userHome, ".zest")
		defaultState = defaultConfig
	}
	if paths.Config == "" {
		paths.Config = defaultConfig
	}
	if paths.State == "" {
		paths.State = defaultState
	}
	paths.StandardConfig = paths.Config
	return paths
}

func xdgDir(getenv func(string) string, name string) (string, string) {
	value := getenv(name)
	if value == "" || !filepath.IsAbs(value) {
		return "", ""
	}
	return filepath.Join(value, "zest"), name
}

const privateFolder = 0o700

func EnsureDir(path string) error {
	if err := createDir(path); err != nil {
		return err
	}
	return makePrivate(path)
}

func MakeStatePrivate(p Paths) error {
	if err := EnsureDir(p.State); err != nil {
		return err
	}
	for _, folder := range []string{p.Snapshots(), p.Exports(), p.Reviews(), p.Originals(), p.extensionStates()} {
		if err := MakePrivateIfPresent(folder); err != nil {
			return err
		}
	}
	return nil
}

func MakePrivateIfPresent(path string) error {
	err := makePrivate(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func createDir(path string) error {
	if info, err := os.Stat(path); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s is not a folder", path)
		}
		return nil
	}
	parent := filepath.Dir(path)
	if parent != path {
		if err := createDir(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(path, privateFolder); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return err
	}
	return os.Chmod(path, privateFolder)
}

func makePrivate(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	perm := info.Mode().Perm()
	if perm&0o077 == 0 {
		return nil
	}
	if err := os.Chmod(path, perm&^0o077); err != nil {
		return fmt.Errorf("%s can be reached by other users (mode %04o), and making it private failed: %w", path, perm, err)
	}
	return nil
}
