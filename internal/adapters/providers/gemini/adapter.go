package gemini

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
	maxResends = 2
	resendWait = 2 * time.Second
)

type Config struct {
	BaseURL   string
	Keys      keyports.KeyStore
	Listed    *wire.ListedModels
	Effort    string
	Logger    contracts.Logger
	Tracer    contracts.Tracer
	Tuning    wire.Tuning
	Sanitizer contracts.Sanitizer
	HideKeys  func(text string) string
}

type endpoints struct {
	server       domain.Server
	interactions string
	models       string
}

type Adapter struct {
	at        endpoints
	keys      keyports.KeyStore
	listed    *wire.ListedModels
	client    *http.Client
	effort    atomic.Pointer[string]
	logger    contracts.Logger
	trace     wire.Trace
	tuning    atomic.Pointer[wire.Tuning]
	sanitizer contracts.Sanitizer
	hideKeys  func(text string) string
	custom    bool
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Keys == nil || cfg.Listed == nil || cfg.Sanitizer == nil || cfg.HideKeys == nil {
		return nil, errors.New("gemini provider: it needs a key store, a place for the model list, a sanitizer and a way to hide keys")
	}
	at, err := endpointsAt(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("gemini provider: the base URL is not usable: %w", err)
	}
	google, err := endpointsAt(DefaultBaseURL)
	if err != nil {
		return nil, fmt.Errorf("gemini provider: the default base URL is not usable: %w", err)
	}
	a := &Adapter{
		at:        at,
		keys:      cfg.Keys,
		listed:    cfg.Listed,
		client:    &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		logger:    wire.LoggerOrSilent(cfg.Logger),
		trace:     wire.NewTrace(cfg.Tracer, cfg.HideKeys),
		sanitizer: cfg.Sanitizer,
		hideKeys:  cfg.HideKeys,
		custom:    at != google,
	}
	if err := a.SetEffort(cfg.Effort); err != nil {
		return nil, fmt.Errorf("gemini provider: the effort level: %w", err)
	}
	if err := a.Retune(cfg.Tuning); err != nil {
		return nil, err
	}
	return a, nil
}

func endpointsAt(base string) (endpoints, error) {
	u, err := domain.Endpoint(base)
	if err != nil {
		return endpoints{}, err
	}
	root := strings.TrimSuffix(u.String(), "/")
	return endpoints{server: domain.ServerOf(u), interactions: root + "/v1/interactions", models: root + "/v1beta/models"}, nil
}

func (a *Adapter) Retune(t wire.Tuning) error {
	if err := t.Validate(1); err != nil {
		return fmt.Errorf("gemini provider: %w", err)
	}
	a.tuning.Store(&t)
	return nil
}

func (a *Adapter) Server() domain.Server {
	return a.at.server
}

func (*Adapter) Name() string {
	return Name
}

func (a *Adapter) Effort() string {
	return *a.effort.Load()
}

func (a *Adapter) SetEffort(level string) error {
	if level != "" {
		if p := wire.EffortProblem(allEfforts, level); p != "" {
			return errors.New("it " + p)
		}
	}
	a.effort.Store(&level)
	return nil
}

func (a *Adapter) effortFor(req domain.Request) string {
	if req.Effort == (domain.Effort{}) {
		return a.Effort()
	}
	return domain.NamedEffort(domain.EffortNow(req.Messages, req.Effort.Start), "")
}

func (a *Adapter) Stream(ctx context.Context, req domain.Request, onText domain.OnText) (domain.Response, error) {
	req.MaxOutputTokens = a.OutputLimit(req.Model, req.MaxOutputTokens)
	body, err := buildBody(req, a.effortFor(req), "")
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the request: " + err.Error()}
	}
	prompt, err := promptTokens(req, body)
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "estimating the request: " + err.Error()}
	}
	r := a.send(ctx, req, body, prompt, onText)
	if r.err != nil {
		return domain.Response{}, r.err
	}
	r.resp.EffortResent = domain.EffortJustChanged(req.Messages)
	r.resp.CompactAt = a.CompactionTrigger(req.Model)
	if fits := a.ContextWindow(req.Model) - int64(req.MaxOutputTokens); fits > 0 {
		r.resp.CompactAt = min(r.resp.CompactAt, fits)
	}
	return r.resp, nil
}

func (a *Adapter) Compact(ctx context.Context, req domain.Request, focus string) (domain.Response, error) {
	req.MaxOutputTokens = a.OutputLimit(req.Model, req.MaxOutputTokens)
	body, err := buildBody(req, a.effortFor(req), wire.CompactPrompt(focus))
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the compaction request: " + err.Error()}
	}
	prompt, err := promptTokens(req, body)
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "estimating the compaction request: " + err.Error()}
	}
	r := a.send(ctx, req, body, prompt, nil)
	if r.err != nil && !r.unusable {
		return domain.Response{}, r.err
	}
	if r.unusable {
		r.resp.Usage = r.err.Usage
	}
	return wire.Compacted(r.resp, Name, "")
}

func (a *Adapter) send(ctx context.Context, req domain.Request, body []byte, prompt int64, onText domain.OnText) attemptResult {
	scope := req.Trace
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}}
		}
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: "loading the API key from " + a.keys.Source() + ": " + err.Error(), Own: domain.OwnWords(err), KeyUnread: true}}
	}
	reqCtx, cancel := wire.LimitRequest(ctx)
	defer cancel()
	var unusable domain.Usage
	retries, resends := 0, 0
	for attempt := 1; ; attempt++ {
		a.trace.Request(scope, attempt, body)
		t := &wire.Timing{Start: time.Now()}
		r := a.attempt(ctx, reqCtx, req.Model, body, prompt, key, onText, t)
		took := time.Since(t.Start)
		if r.err == nil {
			r.resp.FirstChunk = t.FirstEvent
			a.trace.Write(scope, "response", "attempt", attempt, "status", http.StatusOK, "first_byte_ms", t.FirstByte.Milliseconds(), "first_event_ms", t.FirstEvent.Milliseconds(), "duration_ms", took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			r.resp.Usage = withCostOf(r.resp.Usage, unusable)
			return r
		}
		pe := r.err
		unusable = unusable.Add(pe.Usage)
		pe.Usage = unusable
		if r.unusable && resends > 0 {
			pe.Message += fmt.Sprintf(", %d times in a row", resends+1)
		}
		pe.Message = wire.NewKeyHider(a.hideKeys, key).Message(pe.Message)
		maxRetries := a.tuning.Load().MaxRetries
		if note, tooLong := a.tuning.Load().AsksTooLong(r.wait); r.retry && tooLong {
			r.retry = false
			pe.Message += note
		}
		var wait time.Duration
		switch {
		case r.unusable && resends < min(maxResends, maxRetries):
			resends++
			wait = resendWait
		case r.retry && retries < maxRetries:
			retries++
			wait = wire.RetryWait(retries, r.wait)
		default:
			a.trace.Write(scope, "request_failed", "attempt", attempt, "status", pe.Status, "first_byte_ms", t.FirstByte.Milliseconds(), "duration_ms", took.Milliseconds(), "error", pe.Message)
			return r
		}
		a.trace.Write(scope, "retry", "attempt", attempt, "status", pe.Status, "wait_ms", wait.Milliseconds(), "error", pe.Message)
		a.logger.Warn(ctx, "retrying the model request", "session", scope.SessionID, "kind", pe.Kind.String(), "status", pe.Status, "error", pe.Message, "wait", wait.String())
		req.Waits(pe.Kind, wait)
		if stopped := wire.WaitToRetry(ctx, reqCtx, wait); stopped != nil {
			stopped.Usage = unusable
			return attemptResult{err: stopped}
		}
	}
}

func withCostOf(answered, unusable domain.Usage) domain.Usage {
	answered.CostMicroUSD += unusable.CostMicroUSD
	answered.Estimated = answered.Estimated || unusable.Estimated
	return answered
}
