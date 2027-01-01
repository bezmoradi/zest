package anthropic

import "github.com/bezmoradi/zest/internal/adapters/providers/wire"

const (
	Name           = "anthropic"
	DefaultBaseURL = "https://api.anthropic.com"
	APIKeyEnv      = "ANTHROPIC_API_KEY"
	BaseURLEnv     = "ANTHROPIC_BASE_URL"
)

var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

func DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: Name, APIKeyEnv: APIKeyEnv, BaseURL: DefaultBaseURL, BaseURLEnv: BaseURLEnv, CheckBaseURL: checkBaseURL, Efforts: Efforts, SilenceTimeout: wire.DefaultSilenceTimeout}.Read(table, getenv)
}

func checkBaseURL(base string) error {
	_, _, err := messagesEndpoint(base)
	return err
}
