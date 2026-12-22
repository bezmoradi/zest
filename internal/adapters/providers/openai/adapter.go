package openai

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/rand/v2"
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
	idleTimeout       = 90 * time.Second
	requestTimeout    = 60 * time.Minute
	DefaultMaxRetries = 2
	MaxRetries        = 10
	minBackoff        = 500 * time.Millisecond
	maxBackoff        = 8 * time.Second
	maxRetryAfter     = 60 * time.Second
	compactTask       = "Write a summary of the conversation so far, so the work can continue from the summary alone."
	compactClosing    = "Answer with the summary only, as text; call no tools."
)

type Config struct {
	BaseURL    string
	Keys       keyports.KeyStore
	Effort     string
	Logger     contracts.Logger
	Tracer     contracts.Tracer
	MaxRetries int
	CompactAt  int
	AutoOff    bool
	Sanitizer  contracts.Sanitizer
	HideKeys   func(text string) string
}

type Adapter struct {
	server    domain.Server
	endpoint  string
	models    string
	keys      keyports.KeyStore
	client    *http.Client
	effort    atomic.Pointer[string]
	logger    contracts.Logger
	tracer    contracts.Tracer
	compactAt int
	autoOff   bool
	sanitizer contracts.Sanitizer
	hideKeys  func(text string) string
	custom    bool
	retries   int
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Keys == nil {
		return nil, errors.New("openai provider: no key store")
	}
	if cfg.Sanitizer == nil {
		return nil, errors.New("openai provider: no sanitizer")
	}
	if cfg.HideKeys == nil {
		return nil, errors.New("openai provider: no way to hide keys")
	}
	endpoint, server, err := responsesEndpoint(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("openai provider: the base URL is not usable: %w", err)
	}
	defaultEndpoint, _, err := responsesEndpoint(DefaultBaseURL)
	if err != nil {
		return nil, fmt.Errorf("openai provider: the default base URL is not usable: %w", err)
	}
	if cfg.Effort != "" {
		if p := EffortProblem(cfg.Effort); p != "" {
			return nil, fmt.Errorf("openai provider: effort %s, got %q", p, cfg.Effort)
		}
	}
	if cfg.CompactAt <= 0 {
		return nil, fmt.Errorf("openai provider: the compaction trigger must be at least 1 token, got %d", cfg.CompactAt)
	}
	if cfg.MaxRetries < 0 || cfg.MaxRetries > MaxRetries {
		return nil, fmt.Errorf("openai provider: the retry count must be from 0 to %d, got %d", MaxRetries, cfg.MaxRetries)
	}
	a := &Adapter{
		server:    server,
		endpoint:  endpoint,
		models:    strings.TrimSuffix(endpoint, "/responses") + "/models",
		keys:      cfg.Keys,
		client:    &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		logger:    cfg.Logger,
		tracer:    cfg.Tracer,
		compactAt: min(cfg.CompactAt, contextWindow-1),
		autoOff:   cfg.AutoOff,
		sanitizer: cfg.Sanitizer,
		hideKeys:  cfg.HideKeys,
		custom:    endpoint != defaultEndpoint,
		retries:   cfg.MaxRetries,
	}
	if a.logger == nil {
		a.logger = nopLogger{}
	}
	a.effort.Store(&cfg.Effort)
	return a, nil
}

func responsesEndpoint(base string) (string, domain.Server, error) {
	u, err := domain.Endpoint(base)
	if err != nil {
		return "", domain.Server{}, err
	}
	return strings.TrimSuffix(u.String(), "/") + "/responses", domain.ServerOf(u), nil
}

func (a *Adapter) Server() domain.Server {
	return a.server
}

func (a *Adapter) Name() string {
	return Name
}

func (a *Adapter) Effort() string {
	return *a.effort.Load()
}

func (a *Adapter) SetEffort(level string) error {
	if level != "" {
		if p := EffortProblem(level); p != "" {
			return errors.New("it " + p)
		}
	}
	a.effort.Store(&level)
	return nil
}

func (a *Adapter) Stream(ctx context.Context, req domain.Request, onText domain.OnText) (domain.Response, error) {
	body, err := buildBody(req, a.Effort(), nil, false)
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the request: " + err.Error()}
	}
	r, err := a.send(ctx, req.Trace, req.Model, body, onText)
	if err != nil {
		return domain.Response{}, err
	}
	resp := r.resp
	if !a.autoOff {
		resp.CompactAt = int64(a.compactAt)
		if fits := contextWindow - int64(req.MaxOutputTokens); fits > 0 {
			resp.CompactAt = min(resp.CompactAt, fits)
		}
	}
	return resp, nil
}

func (a *Adapter) Compact(ctx context.Context, req domain.Request, focus string) (domain.Response, error) {
	prompt := wire.SummaryInstructions(compactTask, focus, compactClosing)
	body, err := buildBody(req, a.Effort(), []inputMessage{{Role: "user", Content: prompt}}, true)
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the compaction request: " + err.Error()}
	}
	r, err := a.send(ctx, req.Trace, req.Model, body, nil)
	if err != nil {
		return domain.Response{}, err
	}
	resp := r.resp
	summary := strings.TrimSpace(resp.Message.Text())
	if resp.Stop.Kind != domain.StopFinished || summary == "" {
		resp.Stop = domain.StopReason{Kind: domain.StopCompactionFailed, Raw: resp.Stop.Raw, Detail: "the model wrote no summary"}
		return resp, nil
	}
	raw, err := json.Marshal(compactionData{Type: compactionMarker, Summary: summary})
	if err != nil {
		return domain.Response{}, fmt.Errorf("encoding the compaction summary: %w", err)
	}
	resp.Message = domain.Message{Role: domain.RoleAssistant, Blocks: []domain.Block{{Kind: domain.BlockOpaque, Provider: domain.ProviderData{Provider: Name, Raw: raw}}}}
	resp.Stop = domain.StopReason{Kind: domain.StopCompacted, Raw: compactionMarker}
	resp.Usage.Compactions = 1
	return resp, nil
}

type timing struct {
	start      time.Time
	firstByte  time.Duration
	firstEvent time.Duration
}

func (a *Adapter) send(ctx context.Context, scope domain.TraceScope, model string, body []byte, onText domain.OnText) (attemptResult, error) {
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}
		}
		return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: "loading the API key from " + a.keys.Source() + ": " + err.Error()}
	}
	reqCtx, cancel := context.WithTimeoutCause(ctx, requestTimeout, errRequestTimeout)
	defer cancel()
	for attempt := 1; ; attempt++ {
		a.traceRequest(scope, attempt, body)
		t := &timing{start: time.Now()}
		r := a.attempt(ctx, reqCtx, model, body, key, onText, t)
		r.resp.RequestID = key.Redact(r.resp.RequestID)
		if r.err != nil {
			r.err.Message, r.err.RequestID = key.Redact(r.err.Message), key.Redact(r.err.RequestID)
		}
		took := time.Since(t.start)
		pe := r.err
		if pe == nil {
			r.resp.FirstChunk = t.firstEvent
			a.trace(scope, "response", "attempt", attempt, "request_id", r.resp.RequestID, "status", http.StatusOK, "first_byte_ms", t.firstByte.Milliseconds(), "first_event_ms", t.firstEvent.Milliseconds(), "duration_ms", took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			return r, nil
		}
		pe.Message, pe.RequestID = key.Redact(a.hideKeys(pe.Message)), key.Redact(a.hideKeys(pe.RequestID))
		if r.retry && r.wait > maxRetryAfter {
			r.retry = false
			pe.Message += "; the API asks to wait " + wire.WaitText(r.wait) + " before trying again"
		}
		if !r.retry || attempt > a.retries || pe.StreamStarted {
			a.trace(scope, "request_failed", "attempt", attempt, "status", pe.Status, "request_id", pe.RequestID, "first_byte_ms", t.firstByte.Milliseconds(), "duration_ms", took.Milliseconds(), "error", pe.Message)
			return attemptResult{}, pe
		}
		wait := backoff(attempt, r.wait)
		a.trace(scope, "retry", "attempt", attempt, "status", pe.Status, "request_id", pe.RequestID, "wait_ms", wait.Milliseconds(), "error", pe.Message)
		a.logger.Warn(ctx, "retrying the model request", "session", scope.SessionID, "kind", pe.Kind.String(), "status", pe.Status, "request_id", pe.RequestID, "error", pe.Message, "wait", wait.String())
		timer := time.NewTimer(wait)
		select {
		case <-reqCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while waiting to retry"}
			}
			return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorTimeout, Message: "the request ran past its time limit while waiting to retry"}
		case <-timer.C:
		}
	}
}

func backoff(attempt int, hint time.Duration) time.Duration {
	if hint > 0 {
		return hint
	}
	d := min(minBackoff<<(attempt-1), maxBackoff)
	return d - time.Duration(rand.Float64()*0.25*float64(d))
}

func (a *Adapter) trace(scope domain.TraceScope, kind string, fields ...any) {
	if a.tracer == nil {
		return
	}
	a.tracer.Trace(kind, append(scope.Fields(), fields...)...)
}

func (a *Adapter) traceRequest(scope domain.TraceScope, attempt int, body []byte) {
	if a.tracer == nil {
		return
	}
	a.trace(scope, "request", "attempt", attempt, "body", jsontext.Value(body))
}

type nopLogger struct{}

func (nopLogger) Error(context.Context, string, ...any) {}
func (nopLogger) Info(context.Context, string, ...any)  {}
func (nopLogger) Warn(context.Context, string, ...any)  {}
