package anthropic

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

const Name = providerName

const (
	maxKeyEnvBytes = 128
	maxEffortBytes = 32
)

type Settings struct {
	APIKeyEnv string
	KeySource string
	BaseURL   string
	Effort    string
}

var settingKeys = []string{"api_key_env", "key_source", "base_url", "effort"}

func DecodeSettings(table map[string]any) (Settings, error) {
	var s Settings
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
				return Settings{}, fmt.Errorf("unknown key %q in [provider.%s]; keys are case-sensitive: did you mean %q?", k, providerName, known)
			}
		}
		return Settings{}, fmt.Errorf("unknown key %q in [provider.%s]; it takes api_key_env, key_source, base_url and effort", k, providerName)
	}
	var err error
	if s.APIKeyEnv, err = setting(table, "api_key_env", keyEnvProblem); err != nil {
		return Settings{}, err
	}
	if s.KeySource, err = setting(table, "key_source", keySourceProblem); err != nil {
		return Settings{}, err
	}
	if s.BaseURL, err = setting(table, "base_url", baseURLProblem); err != nil {
		return Settings{}, err
	}
	if s.Effort, err = setting(table, "effort", effortProblem); err != nil {
		return Settings{}, err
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
		return "", fmt.Errorf("provider.%s.%s must be a string, got %v", providerName, key, raw)
	}
	if p := problem(value); p != "" {
		return "", fmt.Errorf("provider.%s.%s %s, got %q", providerName, key, p, value)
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

func baseURLProblem(base string) string {
	if _, err := messagesEndpoint(base); err != nil {
		return "is not usable: " + err.Error()
	}
	return ""
}

func effortProblem(effort string) string {
	if effort == "" || len(effort) > maxEffortBytes {
		return fmt.Sprintf("must be an effort level of 1 to %d lowercase letters, such as low, medium or high", maxEffortBytes)
	}
	for _, r := range effort {
		if (r < 'a' || r > 'z') && r != '_' {
			return "must be an effort level in lowercase letters, such as low, medium or high"
		}
	}
	return ""
}
