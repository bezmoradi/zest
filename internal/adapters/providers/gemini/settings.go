package gemini

import "github.com/bezmoradi/zest/internal/adapters/providers/wire"

const (
	Name           = "gemini"
	DefaultBaseURL = "https://generativelanguage.googleapis.com"
	DefaultModel   = helium
	APIKeyEnv      = "GEMINI_API_KEY"
	BaseURLEnv     = "GOOGLE_GEMINI_BASE_URL"
)

func DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: Name, APIKeyEnv: APIKeyEnv, BaseURL: DefaultBaseURL, BaseURLEnv: BaseURLEnv, CheckBaseURL: checkBaseURL, Efforts: allEfforts, SilenceTimeout: wire.DefaultSilenceTimeout}.Read(table, getenv)
}

func checkBaseURL(base string) error {
	_, err := endpointsAt(base)
	return err
}
