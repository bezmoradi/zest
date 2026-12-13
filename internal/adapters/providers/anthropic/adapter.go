package anthropic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/core/contracts"
	"github.com/bezmoradi/zest/internal/core/conversation/ports"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	idleTimeout    = 90 * time.Second
	requestTimeout = 60 * time.Minute
	apiVersion     = "2026-10-21"
	betaFeatures   = "thinking-binding-controls-2026-08-01"
	maxRetries     = 2
	minBackoff     = 500 * time.Millisecond
	maxBackoff     = 8 * time.Second
)

type Config struct {
	BaseURL        string
	Keys           keyports.KeyStore
	Effort         string
	Logger         contracts.Logger
	CompactAt      int
	AutoCompactOff bool
	Tracer         contracts.Tracer
}

type Adapter struct {
	endpoint      string
	keys          keyports.KeyStore
	client        *http.Client
	effort        atomic.Pointer[string]
	logger        contracts.Logger
	compactAt     int
	autoOff       bool
	compactionOff atomic.Bool
	tracer        contracts.Tracer
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Keys == nil {
		return nil, errors.New("anthropic provider: no key store")
	}
	endpoint, err := messagesEndpoint(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("anthropic provider: %w", err)
	}
	if strings.TrimSpace(cfg.Effort) != cfg.Effort {
		return nil, fmt.Errorf("anthropic provider: effort %q has surrounding spaces", cfg.Effort)
	}
	if cfg.CompactAt < MinCompactAtTokens {
		return nil, fmt.Errorf("anthropic provider: the compaction trigger must be at least %d tokens, got %d", MinCompactAtTokens, cfg.CompactAt)
	}
	a := &Adapter{
		endpoint: endpoint,
		keys:     cfg.Keys,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		logger:    cfg.Logger,
		compactAt: cfg.CompactAt,
		autoOff:   cfg.AutoCompactOff,
		tracer:    cfg.Tracer,
	}
	if a.logger == nil {
		a.logger = nopLogger{}
	}
	a.effort.Store(&cfg.Effort)
	return a, nil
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

func messagesEndpoint(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("base URL %q is not a valid URL", base)
	}
	if u.User != nil {
		return "", errors.New("the base URL must not carry user credentials")
	}
	if u.Host == "" || u.Opaque != "" {
		return "", fmt.Errorf("base URL %q has no host", base)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("base URL %q must not have a query or fragment", base)
	}
	switch u.Scheme {
	case "https":
	case "http":
		switch u.Hostname() {
		case "127.0.0.1", "::1", "localhost":
		default:
			return "", fmt.Errorf("base URL %q must use https (http is allowed only for 127.0.0.1, ::1 and localhost)", base)
		}
	default:
		return "", fmt.Errorf("base URL %q must use https", base)
	}
	return strings.TrimRight(u.String(), "/") + "/v1/messages", nil
}

func (a *Adapter) Name() string {
	return providerName
}

type nopLogger struct{}

func (nopLogger) Error(context.Context, string, ...any) {}
func (nopLogger) Info(context.Context, string, ...any)  {}
func (nopLogger) Warn(context.Context, string, ...any)  {}
