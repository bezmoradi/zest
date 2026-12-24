package anthropic

import (
	"fmt"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
)

const (
	Name           = providerName
	DefaultBaseURL = "https://api.anthropic.com"
	APIKeyEnv      = "ANTHROPIC_API_KEY"
	BaseURLEnv     = "ANTHROPIC_BASE_URL"
	maxEffortBytes = 32
)

var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

func DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: Name, APIKeyEnv: APIKeyEnv, BaseURL: DefaultBaseURL, BaseURLEnv: BaseURLEnv, CheckBaseURL: checkBaseURL, EffortProblem: EffortProblem}.Read(table, getenv)
}

func checkBaseURL(base string) error {
	_, _, err := messagesEndpoint(base)
	return err
}

func EffortProblem(effort string) string {
	valid := effort != "" && len(effort) <= maxEffortBytes
	for _, r := range effort {
		if (r < 'a' || r > 'z') && r != '_' {
			valid = false
		}
	}
	if valid {
		return ""
	}
	return fmt.Sprintf("must be an effort level of 1 to %d lowercase letters or underscores, such as low, medium or high", maxEffortBytes)
}
