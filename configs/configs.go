package configs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

const (
	DefaultModel           = "claude-opus-5-5"
	DefaultProvider        = "anthropic"
	DefaultAPIKeyEnv       = "ANTHROPIC_API_KEY"
	DefaultBaseURL         = "https://api.anthropic.com"
	DefaultMaxOutputTokens = 64000
	DefaultMaxTurns        = 100
	DefaultMaxToolCalls    = 100
	DefaultMaxRunCostUSD   = 20
	DefaultShell           = "bash"
	DefaultShellTimeout    = 120 * time.Second
	DefaultMaxOutputBytes  = 65536
	DefaultCompactAtTokens = 150_000
	DefaultTheme           = "default"
	MinCompactAtTokens     = 50_000
	microUSDPerUSD         = 1_000_000
	RetentionDaysEnv       = "ZEST_SESSIONS_RETENTION_DAYS"
	maxRetentionDays       = 100_000
)

type Config struct {
	Model              string
	Provider           string
	APIKeyEnv          string
	BaseURL            string
	MaxOutputTokens    int
	MaxTurns           int
	MaxToolCalls       int
	MaxRunCostMicroUSD int64
	Shell              string
	ShellTimeout       time.Duration
	MaxOutputBytes     int
	RetentionDays      int
	CompactAtTokens    int
	Theme              string
	Paths              Paths
	User               User
}

type Paths struct {
	Config string
	State  string
}

func (p Paths) Logs() string { return filepath.Join(p.State, "logs") }

func (p Paths) Sessions() string { return filepath.Join(p.State, "sessions") }

func Load(getenv func(string) string) (Config, error) {
	paths, err := resolvePaths(getenv, runtime.GOOS)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		Model:              DefaultModel,
		Provider:           DefaultProvider,
		APIKeyEnv:          DefaultAPIKeyEnv,
		BaseURL:            DefaultBaseURL,
		MaxOutputTokens:    DefaultMaxOutputTokens,
		MaxTurns:           DefaultMaxTurns,
		MaxToolCalls:       DefaultMaxToolCalls,
		MaxRunCostMicroUSD: DefaultMaxRunCostUSD * microUSDPerUSD,
		Shell:              DefaultShell,
		ShellTimeout:       DefaultShellTimeout,
		MaxOutputBytes:     DefaultMaxOutputBytes,
		CompactAtTokens:    DefaultCompactAtTokens,
		Theme:              DefaultTheme,
		Paths:              paths,
	}
	if base := getenv("ANTHROPIC_BASE_URL"); base != "" {
		cfg.BaseURL = base
	}
	days, err := retentionDays(getenv(RetentionDaysEnv))
	if err != nil {
		return Config{}, err
	}
	cfg.RetentionDays = days
	user, err := LoadUser(paths.UserConfig())
	if err != nil {
		return Config{}, err
	}
	cfg.User = user
	if user.CompactAtTokens != 0 {
		cfg.CompactAtTokens = user.CompactAtTokens
	}
	if user.Theme != "" {
		cfg.Theme = user.Theme
	}
	return cfg, nil
}

func retentionDays(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	days, err := strconv.Atoi(value)
	if err != nil || days < 1 || days > maxRetentionDays {
		return 0, fmt.Errorf("%s must be a whole number of days from 1 to %d, got %q", RetentionDaysEnv, maxRetentionDays, value)
	}
	return days, nil
}

func resolvePaths(getenv func(string) string, goos string) (Paths, error) {
	if home := getenv("ZEST_HOME"); home != "" {
		if !filepath.IsAbs(home) {
			return Paths{}, fmt.Errorf("ZEST_HOME must be an absolute path, got %q", home)
		}
		return Paths{Config: home, State: home}, nil
	}
	userHome := getenv("HOME")
	if userHome == "" {
		return Paths{}, errors.New("HOME is not set, and neither is ZEST_HOME")
	}
	configDir := xdgDir(getenv, "XDG_CONFIG_HOME")
	stateDir := xdgDir(getenv, "XDG_STATE_HOME")
	if goos == "darwin" {
		macDir := filepath.Join(userHome, "Library", "Application Support", "zest")
		if configDir == "" {
			configDir = macDir
		}
		if stateDir == "" {
			stateDir = macDir
		}
		return Paths{Config: configDir, State: stateDir}, nil
	}
	if configDir == "" {
		configDir = filepath.Join(userHome, ".config", "zest")
	}
	if stateDir == "" {
		stateDir = filepath.Join(userHome, ".local", "state", "zest")
	}
	return Paths{Config: configDir, State: stateDir}, nil
}

func xdgDir(getenv func(string) string, name string) string {
	value := getenv(name)
	if value == "" || !filepath.IsAbs(value) {
		return ""
	}
	return filepath.Join(value, "zest")
}

func EnsureDir(path string) error {
	if info, err := os.Stat(path); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s is not a folder", path)
		}
		return nil
	}
	parent := filepath.Dir(path)
	if parent != path {
		if err := EnsureDir(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return err
	}
	return os.Chmod(path, 0o700)
}
