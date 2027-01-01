package anthropic

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/contracts"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
	"github.com/bezmoradi/zest/internal/core/conversation/ports"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	apiVersion = "2026-10-21"

	betaThinkingBinding = "thinking-binding-controls-2026-08-01"
	blockBindingField   = "block_binding"
)

type Config struct {
	BaseURL      string
	Keys         keyports.KeyStore
	Listed       *wire.ListedModels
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
	listed        *wire.ListedModels
	client        *http.Client
	effort        atomic.Pointer[string]
	logger        contracts.Logger
	tuning        atomic.Pointer[wire.Tuning]
	compactionOff atomic.Bool
	refusedBetas  sync.Map
	trace         wire.Trace
	sanitizer     contracts.Sanitizer
	hideKeys      func(text string) string
	custom        bool
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Keys == nil {
		return nil, errors.New("anthropic provider: no key store")
	}
	if cfg.Listed == nil {
		return nil, errors.New("anthropic provider: no place for the model list")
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
	if cfg.Effort != "" {
		if p := wire.EffortProblem(Efforts, cfg.Effort); p != "" {
			return nil, fmt.Errorf("anthropic provider: effort %s, got %q", p, cfg.Effort)
		}
	}
	a := &Adapter{
		server:   server,
		endpoint: endpoint,
		cache:    cacheFiveMinutes,
		keys:     cfg.Keys,
		listed:   cfg.Listed,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		logger:    wire.LoggerOrSilent(cfg.Logger),
		trace:     wire.NewTrace(cfg.Tracer, cfg.HideKeys),
		sanitizer: cfg.Sanitizer,
		hideKeys:  cfg.HideKeys,
		custom:    endpoint != defaultEndpoint,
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

func (a *Adapter) cacheFor(req domain.Request) cacheControl {
	if req.Brief {
		return cacheFiveMinutes
	}
	return a.cache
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
	if level != "" {
		if p := wire.EffortProblem(Efforts, level); p != "" {
			return errors.New("it " + p)
		}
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
	return Name
}
