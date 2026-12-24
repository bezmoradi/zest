package openai

import (
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
)

const (
	Name           = "openai"
	DefaultBaseURL = "https://api.openai.com/v1"
	DefaultModel   = "gpt-6.2-sol"
	APIKeyEnv      = "OPENAI_API_KEY"
	BaseURLEnv     = "OPENAI_BASE_URL"
)

var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

func DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: Name, APIKeyEnv: APIKeyEnv, BaseURL: DefaultBaseURL, BaseURLEnv: BaseURLEnv, CheckBaseURL: checkBaseURL, EffortProblem: EffortProblem}.Read(table, getenv)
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
