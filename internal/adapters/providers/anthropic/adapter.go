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
	DefaultBaseURL        = "https://api.anthropic.com"
	DefaultIdleTimeout    = 90 * time.Second
	DefaultRequestTimeout = 60 * time.Minute

	apiVersion   = "2026-10-21"
	betaFeatures = "thinking-binding-controls-2026-08-01"
	maxRetries   = 2
	minBackoff   = 500 * time.Millisecond
	maxBackoff   = 8 * time.Second
)

type Config struct {
	BaseURL        string
	Keys           keyports.KeyStore
	HTTPClient     *http.Client
	Effort         string
	Logger         contracts.Logger
	IdleTimeout    time.Duration
	RequestTimeout time.Duration
	CompactAt      int
	AutoCompactOff bool
}

type Adapter struct {
	endpoint       string
	keys           keyports.KeyStore
	client         *http.Client
	effort         string
	logger         contracts.Logger
	idleTimeout    time.Duration
	requestTimeout time.Duration
	compactAt      int
	autoOff        bool
	compactionOff  atomic.Bool
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Keys == nil {
		return nil, errors.New("anthropic provider: no key store")
	}
	base := cfg.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	endpoint, err := messagesEndpoint(base)
	if err != nil {
		return nil, fmt.Errorf("anthropic provider: %w", err)
	}
	if strings.TrimSpace(cfg.Effort) != cfg.Effort {
		return nil, fmt.Errorf("anthropic provider: effort %q has surrounding spaces", cfg.Effort)
	}
	if cfg.IdleTimeout < 0 || cfg.RequestTimeout < 0 {
		return nil, errors.New("anthropic provider: timeouts can't be negative")
	}
	if cfg.CompactAt == 0 {
		cfg.CompactAt = DefaultCompactAtTokens
	}
	if cfg.CompactAt < MinCompactAtTokens {
		return nil, fmt.Errorf("anthropic provider: the compaction trigger must be at least %d tokens, got %d", MinCompactAtTokens, cfg.CompactAt)
	}
	a := &Adapter{
		endpoint:       endpoint,
		keys:           cfg.Keys,
		client:         noRedirects(cfg.HTTPClient),
		effort:         cfg.Effort,
		logger:         cfg.Logger,
		idleTimeout:    cfg.IdleTimeout,
		requestTimeout: cfg.RequestTimeout,
		compactAt:      cfg.CompactAt,
		autoOff:        cfg.AutoCompactOff,
	}
	if a.idleTimeout == 0 {
		a.idleTimeout = DefaultIdleTimeout
	}
	if a.requestTimeout == 0 {
		a.requestTimeout = DefaultRequestTimeout
	}
	if a.logger == nil {
		a.logger = nopLogger{}
	}
	return a, nil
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

func noRedirects(c *http.Client) *http.Client {
	var out http.Client
	if c != nil {
		out = *c
	}
	out.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &out
}

func (a *Adapter) Name() string {
	return providerName
}

type nopLogger struct{}

func (nopLogger) Error(context.Context, string, ...any) {}
func (nopLogger) Fatal(error)                           {}
func (nopLogger) Info(context.Context, string, ...any)  {}
func (nopLogger) Warn(context.Context, string, ...any)  {}
