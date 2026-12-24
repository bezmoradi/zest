package anthropic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/contracts"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
	"github.com/bezmoradi/zest/internal/core/conversation/ports"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	idleTimeout    = 90 * time.Second
	requestTimeout = 60 * time.Minute
	apiVersion     = "2026-10-21"
	betaFeatures   = "thinking-binding-controls-2026-08-01"
	minBackoff     = 500 * time.Millisecond
	maxBackoff     = 8 * time.Second
	maxRetryAfter  = 60 * time.Second
)

type Config struct {
	BaseURL      string
	Keys         keyports.KeyStore
	Effort       string
	Logger       contracts.Logger
	Tuning       wire.Tuning
	CacheOneHour bool
	Tracer       contracts.Tracer
	Sanitizer    contracts.Sanitizer
	HideKeys     func(text string) string
}

type Adapter struct {
	server        domain.Server
	endpoint      string
	cache         cacheControl
	keys          keyports.KeyStore
	client        *http.Client
	effort        atomic.Pointer[string]
	logger        contracts.Logger
	tuning        atomic.Pointer[wire.Tuning]
	compactionOff atomic.Bool
	tracer        contracts.Tracer
	sanitizer     contracts.Sanitizer
	hideKeys      func(text string) string
	custom        bool
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Keys == nil {
		return nil, errors.New("anthropic provider: no key store")
	}
	if cfg.Sanitizer == nil {
		return nil, errors.New("anthropic provider: no sanitizer")
	}
	if cfg.HideKeys == nil {
		return nil, errors.New("anthropic provider: no way to hide keys")
	}
	endpoint, server, err := messagesEndpoint(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("anthropic provider: the base URL is not usable: %w", err)
	}
	defaultEndpoint, _, err := messagesEndpoint(DefaultBaseURL)
	if err != nil {
		return nil, fmt.Errorf("anthropic provider: the default base URL is not usable: %w", err)
	}
	if strings.TrimSpace(cfg.Effort) != cfg.Effort {
		return nil, fmt.Errorf("anthropic provider: effort %q has surrounding spaces", cfg.Effort)
	}
	a := &Adapter{
		server:   server,
		endpoint: endpoint,
		cache:    cacheFiveMinutes,
		keys:     cfg.Keys,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		logger:    cfg.Logger,
		tracer:    cfg.Tracer,
		sanitizer: cfg.Sanitizer,
		hideKeys:  cfg.HideKeys,
		custom:    endpoint != defaultEndpoint,
	}
	if a.logger == nil {
		a.logger = nopLogger{}
	}
	if cfg.CacheOneHour {
		a.cache = cacheOneHour
	}
	a.effort.Store(&cfg.Effort)
	if err := a.Retune(cfg.Tuning); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *Adapter) Retune(t wire.Tuning) error {
	if err := t.Validate(MinCompactAtTokens); err != nil {
		return fmt.Errorf("anthropic provider: %w", err)
	}
	a.tuning.Store(&t)
	return nil
}

func (a *Adapter) Effort() string {
	return *a.effort.Load()
}

func (a *Adapter) SetEffort(level string) error {
	if problem := EffortProblem(level); level != "" && problem != "" {
		return errors.New("it " + problem)
	}
	a.effort.Store(&level)
	return nil
}

func messagesEndpoint(base string) (string, domain.Server, error) {
	u, err := domain.Endpoint(base)
	if err != nil {
		return "", domain.Server{}, err
	}
	return strings.TrimRight(u.String(), "/") + "/v1/messages", domain.ServerOf(u), nil
}

func (a *Adapter) Server() domain.Server {
	return a.server
}

func (a *Adapter) Name() string {
	return providerName
}

type nopLogger struct{}

func (nopLogger) Error(context.Context, string, ...any) {}
func (nopLogger) Info(context.Context, string, ...any)  {}
func (nopLogger) Warn(context.Context, string, ...any)  {}
