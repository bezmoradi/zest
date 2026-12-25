package responses

import (
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Service struct {
	Name           string
	Label          string
	DefaultBaseURL string
	DefaultModel   string
	APIKeyEnv      string
	BaseURLEnv     string
	Efforts        []string
	Images         domain.ImageLimits
	Models         []ModelChoice

	keyPath     string
	searchTool  string
	silence     time.Duration
	facts       func(model string) Model
	readModels  func(list []byte) ([]Model, error)
	features    func(model string) []string
	cacheFields func(model, session string) cacheFields
	reported    func(u *apiUsage) (usd float64, ok bool)
	failureKind func(e apiError) (domain.ErrorKind, bool)
	keyRefusal  func(status int, answer []byte) string

	systemInstructions bool
}

type ModelChoice struct {
	ID       string
	Name     string
	Strength string
}

func (s *Service) ListsModels() bool {
	return s.readModels != nil
}

func (s *Service) DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: s.Name, APIKeyEnv: s.APIKeyEnv, BaseURL: s.DefaultBaseURL, BaseURLEnv: s.BaseURLEnv, CheckBaseURL: checkBaseURL, Efforts: s.Efforts}.Read(table, getenv)
}

func checkBaseURL(base string) error {
	_, _, err := responsesEndpoint(base)
	return err
}
