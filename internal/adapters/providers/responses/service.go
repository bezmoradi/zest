package responses

import (
	"cmp"
	"context"
	"strings"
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
	Models         []domain.ModelChoice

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
	ownServer          bool
	countsCuts         bool
	signIn             string
	searchRefusal      func(message string) (notice string)
	checkAddress       func(base string) error
	offered            func(ctx context.Context, a *Adapter) ([]domain.ModelChoice, error)
	names              func(model string) bool
	shows              func(ctx context.Context, a *Adapter, model string) (Model, bool, error)
}

func (s *Service) blockOrigin() string {
	return cmp.Or(s.origin, s.Name)
}

func (s *Service) ListsModels() bool {
	return s.facts == nil
}

func (s *Service) Owns(model string) bool {
	return s.names != nil && s.names(model)
}

func (s *Service) DecodeSettings(table map[string]any, getenv func(string) string) (wire.Settings, error) {
	return wire.SettingsReader{Provider: s.Name, APIKeyEnv: s.APIKeyEnv, BaseURL: s.DefaultBaseURL, BaseURLEnv: s.BaseURLEnv, CheckBaseURL: s.addressCheck(), Efforts: s.Efforts, SilenceTimeout: s.silence, OwnServer: s.ownServer}.Read(table, getenv)
}

func (s *Service) addressCheck() func(base string) error {
	if s.checkAddress != nil {
		return s.checkAddress
	}
	return checkBaseURL
}

func (s *Service) at(endpoint string) *Service {
	if !s.ownServer {
		return s
	}
	here := *s
	here.origin = s.Name + " at " + strings.TrimSuffix(endpoint, responsesPath)
	return &here
}

func checkBaseURL(base string) error {
	_, _, err := responsesEndpoint(base)
	return err
}
