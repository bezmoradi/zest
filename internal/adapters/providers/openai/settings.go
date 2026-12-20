package openai

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

const (
	Name           = "openai"
	DefaultBaseURL = "https://api.openai.com/v1"
	DefaultModel   = "gpt-6.2-sol"
	APIKeyEnv      = "OPENAI_API_KEY"
	BaseURLEnv     = "OPENAI_BASE_URL"
	fromFile       = "the config file"
	maxKeyEnvBytes = 128
)

var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

type Settings struct {
	APIKeyEnv   string
	KeySource   string
	BaseURL     string
	BaseURLFrom string
	Effort      string
	MaxRetries  int
}

var settingKeys = []string{"api_key_env", "key_source", "base_url", "effort", "max_retries"}

func DecodeSettings(table map[string]any, getenv func(string) string) (Settings, error) {
	s := Settings{APIKeyEnv: APIKeyEnv, BaseURL: DefaultBaseURL, MaxRetries: DefaultMaxRetries}
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if slices.Contains(settingKeys, k) {
			continue
		}
		for _, known := range settingKeys {
			if strings.EqualFold(known, k) {
				return Settings{}, fmt.Errorf("unknown key %q in [provider.%s]; keys are case-sensitive: did you mean %q?", k, Name, known)
			}
		}
		return Settings{}, fmt.Errorf("unknown key %q in [provider.%s]; it takes api_key_env, key_source, base_url, effort and max_retries", k, Name)
	}
	keyEnv, err := setting(table, "api_key_env", keyEnvProblem)
	if err != nil {
		return Settings{}, err
	}
	if keyEnv != "" {
		s.APIKeyEnv = keyEnv
	}
	if s.KeySource, err = setting(table, "key_source", keySourceProblem); err != nil {
		return Settings{}, err
	}
	base, err := setting(table, "base_url", anyText)
	if err != nil {
		return Settings{}, err
	}
	if base != "" {
		if err := checkBaseURL(base); err != nil {
			return Settings{}, fmt.Errorf("provider.%s.base_url is not usable: %w", Name, err)
		}
		s.BaseURL, s.BaseURLFrom = base, fromFile
	}
	if s.Effort, err = setting(table, "effort", EffortProblem); err != nil {
		return Settings{}, err
	}
	if raw, ok := table["max_retries"]; ok {
		n, isInt := raw.(int64)
		if !isInt || n < 0 || n > MaxRetries {
			return Settings{}, fmt.Errorf("provider.%s.max_retries must be a whole number of retries from 0 (no retry) to %d, got %v", Name, MaxRetries, raw)
		}
		s.MaxRetries = int(n)
	}
	if base := getenv(BaseURLEnv); base != "" {
		if err := checkBaseURL(base); err != nil {
			return Settings{}, &BaseURLEnvError{err: err}
		}
		s.BaseURL, s.BaseURLFrom = base, BaseURLEnv
	}
	return s, nil
}

func setting(table map[string]any, key string, problem func(string) string) (string, error) {
	raw, ok := table[key]
	if !ok {
		return "", nil
	}
	value, isString := raw.(string)
	if !isString {
		return "", fmt.Errorf("provider.%s.%s must be a string, got %v", Name, key, raw)
	}
	if p := problem(value); p != "" {
		return "", fmt.Errorf("provider.%s.%s %s, got %q", Name, key, p, value)
	}
	return value, nil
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

func keySourceProblem(source string) string {
	if source == "" {
		return "must name a key source"
	}
	return ""
}

func anyText(string) string {
	return ""
}

func checkBaseURL(base string) error {
	_, _, err := responsesEndpoint(base)
	return err
}

func EffortProblem(effort string) string {
	if slices.Contains(Efforts, effort) {
		return ""
	}
	return "must be one of " + strings.Join(Efforts, ", ")
}

type BaseURLEnvError struct{ err error }

func (e *BaseURLEnvError) Error() string { return BaseURLEnv + " is not usable: " + e.err.Error() }

func (e *BaseURLEnvError) Unwrap() error { return e.err }
