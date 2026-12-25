package responses

import (
	"cmp"
	"context"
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

	origin             string
	namespace          string
	noOutputLimit      bool
	explain            func(e apiError) (kind domain.ErrorKind, message string, ok bool)
	systemInstructions bool
	noToolChoice       bool
	countsCuts         bool
	signIn             string
	searchRefusal      func(message string) (notice string)
	readAddress        func(value string) string
	checkAddress       func(base string) error
	prepare            func(ctx context.Context, a *Adapter, model string) (Model, *domain.ProviderError)
	installed          func(ctx context.Context, a *Adapter) ([]ModelChoice, error)
	shows              func(ctx context.Context, a *Adapter, model string) (Model, bool, error)
}

type ModelChoice struct {
	ID       string
	Name     string
	Strength string
}

func (s *Service) blockOrigin() string {
	return cmp.Or(s.origin, s.Name)
}

func (s *Service) ListsModels() bool {
	return s.facts == nil
}

func (s *Service) DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: s.Name, APIKeyEnv: s.APIKeyEnv, BaseURL: s.DefaultBaseURL, BaseURLEnv: s.BaseURLEnv, ReadBaseURLEnv: s.readAddress, CheckBaseURL: s.addressCheck(), Efforts: s.Efforts}.Read(table, getenv)
}

func (s *Service) addressCheck() func(base string) error {
	if s.checkAddress != nil {
		return s.checkAddress
	}
	return checkBaseURL
}

func (s *Service) NeedsKey() bool {
	return s.APIKeyEnv != ""
}

func checkBaseURL(base string) error {
	_, _, err := responsesEndpoint(base)
	return err
}
