package wire

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	DefaultMaxRetries = 2
	MaxRetries        = 100
	maxRetryWaitKey   = "max_retry_wait_seconds"
	silenceTimeoutKey = "silence_timeout_seconds"
	fromFile          = "the config file"
	maxKeyEnvBytes    = 128
)

var (
	keySettings   = []string{"api_key_env", "key_source"}
	otherSettings = []string{"base_url", "effort", "max_retries", maxRetryWaitKey, silenceTimeoutKey}
	ownServerKeys = []string{serverModelKey, serverFormatKey, serverModelsKey}
)

type Settings struct {
	APIKeyEnv   string
	KeySource   string
	BaseURL     string
	BaseURLFrom string
	Effort      string
	MaxRetries  int

	MaxRetryWait   time.Duration
	SilenceTimeout time.Duration

	Server ServerSettings
}

type SettingsReader struct {
	Provider   string
	APIKeyEnv  string
	BaseURL    string
	BaseURLEnv string

	CheckBaseURL func(base string) error
	Efforts      []string

	SilenceTimeout time.Duration

	OwnServer bool
}

type BaseURLEnvError struct {
	name string
	err  error
}

func (e *BaseURLEnvError) Error() string { return e.name + " is not usable: " + e.err.Error() }

func (e *BaseURLEnvError) Unwrap() error { return e.err }

func (r SettingsReader) Read(table map[string]any, getenv func(string) string) (Settings, error) {
	s := Settings{APIKeyEnv: r.APIKeyEnv, BaseURL: r.BaseURL, MaxRetries: DefaultMaxRetries, MaxRetryWait: defaultMaxRetryWait, SilenceTimeout: r.SilenceTimeout}
	if err := r.checkKeys(table); err != nil {
		return Settings{}, err
	}
	if r.OwnServer {
		server, err := r.server(table)
		if err != nil {
			return Settings{}, err
		}
		s.Server = server
	}
	keyEnv, err := r.text(table, "api_key_env", keyEnvProblem)
	if err != nil {
		return Settings{}, err
	}
	if keyEnv != "" {
		s.APIKeyEnv = keyEnv
	}
	if s.KeySource, err = r.text(table, "key_source", anyText); err != nil {
		return Settings{}, err
	}
	base, err := r.text(table, "base_url", anyText)
	if err != nil {
		return Settings{}, err
	}
	if _, ok := table["base_url"]; ok {
		if err := r.CheckBaseURL(base); err != nil {
			return Settings{}, fmt.Errorf("provider.%s.base_url is not usable: %w", r.Provider, err)
		}
		s.BaseURL, s.BaseURLFrom = base, fromFile
	}
	if r.OwnServer {
		s.SilenceTimeout = conversation.ServerSilence(base, s.SilenceTimeout)
	}
	if s.Effort, err = r.text(table, "effort", func(level string) string { return EffortProblem(r.Efforts, level) }); err != nil {
		return Settings{}, err
	}
	if n, ok, err := r.whole(table, "max_retries", 0, MaxRetries, "retries", " (no retry)"); err != nil {
		return Settings{}, err
	} else if ok {
		s.MaxRetries = n
	}
	if n, ok, err := r.whole(table, maxRetryWaitKey, 0, inSeconds(maxRetryWaitLimit), "seconds", " (no such wait)"); err != nil {
		return Settings{}, err
	} else if ok {
		s.MaxRetryWait = time.Duration(n) * time.Second
	}
	if n, ok, err := r.whole(table, silenceTimeoutKey, inSeconds(MinSilenceTimeout), inSeconds(MaxSilenceTimeout), "seconds", ""); err != nil {
		return Settings{}, err
	} else if ok {
		s.SilenceTimeout = time.Duration(n) * time.Second
	}
	if base := getenv(r.BaseURLEnv); base != "" {
		if err := r.CheckBaseURL(base); err != nil {
			return Settings{}, &BaseURLEnvError{name: r.BaseURLEnv, err: err}
		}
		s.BaseURL, s.BaseURLFrom = base, r.BaseURLEnv
	}
	return s, nil
}

func (r SettingsReader) checkKeys(table map[string]any) error {
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	settings := slices.Concat(keySettings, otherSettings)
	if r.OwnServer {
		settings = slices.Concat(ownServerKeys, settings)
	}
	last := len(settings) - 1
	for _, k := range keys {
		if slices.Contains(settings, k) {
			continue
		}
		for _, known := range settings {
			if strings.EqualFold(known, k) {
				return fmt.Errorf("unknown key %q in [provider.%s]; keys are case-sensitive: did you mean %q?", k, r.Provider, known)
			}
		}
		if near, ok := conversation.Closest(k, settings); ok {
			return fmt.Errorf("unknown key %q in [provider.%s]; did you mean %q?", k, r.Provider, near)
		}
		return fmt.Errorf("unknown key %q in [provider.%s]; it takes %s and %s", k, r.Provider, strings.Join(settings[:last], ", "), settings[last])
	}
	return nil
}

func (r SettingsReader) whole(table map[string]any, key string, least, most int, unit, leastMeans string) (int, bool, error) {
	raw, ok := table[key]
	if !ok {
		return 0, false, nil
	}
	n, isInt := raw.(int64)
	if !isInt || n < int64(least) || n > int64(most) {
		return 0, false, fmt.Errorf("provider.%s.%s must be a whole number of %s from %d%s to %d, got %s", r.Provider, key, unit, least, leastMeans, most, Written(raw))
	}
	return int(n), true, nil
}

func inSeconds(d time.Duration) int { return int(d / time.Second) }

func (r SettingsReader) text(table map[string]any, key string, problem func(string) string) (string, error) {
	raw, ok := table[key]
	if !ok {
		return "", nil
	}
	value, isString := raw.(string)
	if !isString {
		return "", fmt.Errorf("provider.%s.%s must be a string, got %s", r.Provider, key, Written(raw))
	}
	if p := problem(value); p != "" {
		return "", fmt.Errorf("provider.%s.%s %s, got %q", r.Provider, key, p, value)
	}
	return value, nil
}

func EffortProblem(levels []string, level string) string {
	if slices.Contains(levels, level) {
		return ""
	}
	return "must be one of " + strings.Join(levels, ", ")
}

func keyEnvProblem(name string) string {
	if name == "" || len(name) > maxKeyEnvBytes {
		return fmt.Sprintf("must be an environment variable name of 1 to %d bytes", maxKeyEnvBytes)
	}
	for i, r := range name {
		letter := r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
		if !letter && (i == 0 || r < '0' || r > '9') {
			return "must be an environment variable name: letters, digits and underscores, not starting with a digit"
		}
	}
	return ""
}

func anyText(string) string {
	return ""
}

func Written(raw any) string {
	switch v := raw.(type) {
	case string:
		return strconv.Quote(v)
	case float64:
		text := strconv.FormatFloat(v, 'g', -1, 64)
		if !strings.ContainsAny(text, ".en") {
			text += ".0"
		}
		return text
	case map[string]any:
		return "a table"
	case []any:
		return "a list"
	}
	return fmt.Sprint(raw)
}
