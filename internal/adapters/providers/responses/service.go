package responses

import (
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Service struct {
	Name           string
	DefaultBaseURL string
	DefaultModel   string
	APIKeyEnv      string
	BaseURLEnv     string
	Efforts        []string
	Images         domain.ImageLimits
	Models         []ModelChoice

	contextWindow  int64
	searchMicroUSD int64
	features       func(model string) []string
	priced         func(model string, u domain.Usage) domain.Usage
}

type ModelChoice struct {
	ID       string
	Name     string
	Strength string
}

func (s *Service) DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: s.Name, APIKeyEnv: s.APIKeyEnv, BaseURL: s.DefaultBaseURL, BaseURLEnv: s.BaseURLEnv, CheckBaseURL: checkBaseURL, Efforts: s.Efforts}.Read(table, getenv)
}

func checkBaseURL(base string) error {
	_, _, err := responsesEndpoint(base)
	return err
}
