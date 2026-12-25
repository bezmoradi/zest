package gemini

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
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
	requestTimeout = 60 * time.Minute
	maxRetryAfter  = 60 * time.Second
	maxResends     = 2
	resendWait     = 2 * time.Second
	compactTask    = "Write a summary of the conversation so far, so the work can continue from the summary alone."
	compactClosing = "Answer with the summary only, as text; call no tools."
)

type Config struct {
	BaseURL   string
	Keys      keyports.KeyStore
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
	client    *http.Client
	effort    atomic.Pointer[string]
	logger    contracts.Logger
	tracer    contracts.Tracer
	tuning    atomic.Pointer[wire.Tuning]
	sanitizer contracts.Sanitizer
	hideKeys  func(text string) string
	custom    bool
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Keys == nil || cfg.Sanitizer == nil || cfg.HideKeys == nil {
		return nil, errors.New("gemini provider: it needs a key store, a sanitizer and a way to hide keys")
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
		client:    &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		logger:    cfg.Logger,
		tracer:    cfg.Tracer,
		sanitizer: cfg.Sanitizer,
		hideKeys:  cfg.HideKeys,
		custom:    at != google,
	}
	if a.logger == nil {
		a.logger = nopLogger{}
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
	t.CompactAt = min(t.CompactAt, contextWindow-1)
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
	if tuning := a.tuning.Load(); !tuning.AutoCompactOff {
		r.resp.CompactAt = min(int64(tuning.CompactAt), contextWindow-int64(req.MaxOutputTokens))
	}
	return r.resp, nil
}

func (a *Adapter) Compact(ctx context.Context, req domain.Request, focus string) (domain.Response, error) {
	body, err := buildBody(req, a.effortFor(req), wire.SummaryInstructions(compactTask, focus, compactClosing))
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
	resp := r.resp
	summary := strings.TrimSpace(resp.Message.Text())
	if r.unusable || resp.Stop.Kind != domain.StopFinished || wire.SaysNothing(summary) {
		if r.unusable {
			resp.Usage = r.err.Usage
		}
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
	resp.Summary = summary
	return resp, nil
}

type timing struct {
	start      time.Time
	firstByte  time.Duration
	firstEvent time.Duration
}

func (a *Adapter) send(ctx context.Context, req domain.Request, body []byte, prompt int64, onText domain.OnText) attemptResult {
	scope := req.Trace
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}}
		}
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: "loading the API key from " + a.keys.Source() + ": " + err.Error()}}
	}
	reqCtx, cancel := context.WithTimeoutCause(ctx, requestTimeout, errRequestTimeout)
	defer cancel()
	var unusable domain.Usage
	retries, resends := 0, 0
	for attempt := 1; ; attempt++ {
		a.traceRequest(scope, attempt, body)
		t := &timing{start: time.Now()}
		r := a.attempt(ctx, reqCtx, req.Model, body, prompt, key, onText, t)
		took := time.Since(t.start)
		if r.err == nil {
			r.resp.FirstChunk = t.firstEvent
			a.trace(scope, "response", "attempt", attempt, "status", http.StatusOK, "first_byte_ms", t.firstByte.Milliseconds(), "first_event_ms", t.firstEvent.Milliseconds(), "duration_ms", took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			r.resp.Usage = withCostOf(r.resp.Usage, unusable)
			return r
		}
		pe := r.err
		unusable = unusable.Add(pe.Usage)
		pe.Usage = unusable
		if r.unusable && resends > 0 {
			pe.Message += fmt.Sprintf(", %d times in a row", resends+1)
		}
		pe.Message = a.keysBeside(key).Message(pe.Message)
		maxRetries := a.tuning.Load().MaxRetries
		if r.retry && r.wait > maxRetryAfter {
			r.retry = false
			pe.Message += "; the API asks to wait " + wire.WaitText(r.wait) + " before trying again"
		}
		var wait time.Duration
		switch {
		case r.unusable && resends < min(maxResends, maxRetries):
			resends++
			wait = resendWait
		case r.retry && retries < maxRetries && !pe.StreamStarted:
			retries++
			wait = wire.RetryWait(retries, r.wait)
		default:
			a.trace(scope, "request_failed", "attempt", attempt, "status", pe.Status, "first_byte_ms", t.firstByte.Milliseconds(), "duration_ms", took.Milliseconds(), "error", pe.Message)
			return r
		}
		a.trace(scope, "retry", "attempt", attempt, "status", pe.Status, "wait_ms", wait.Milliseconds(), "error", pe.Message)
		a.logger.Warn(ctx, "retrying the model request", "session", scope.SessionID, "kind", pe.Kind.String(), "status", pe.Status, "error", pe.Message, "wait", wait.String())
		req.Waits(pe.Kind, wait)
		timer := time.NewTimer(wait)
		select {
		case <-reqCtx.Done():
			timer.Stop()
			stopped := &domain.ProviderError{Kind: domain.ErrorTimeout, Message: "the request ran past its time limit while waiting to retry", Usage: unusable}
			if ctx.Err() != nil {
				stopped.Kind, stopped.Message = domain.ErrorCancelled, "cancelled while waiting to retry"
			}
			return attemptResult{err: stopped}
		case <-timer.C:
		}
	}
}

func withCostOf(answered, unusable domain.Usage) domain.Usage {
	answered.CostMicroUSD += unusable.CostMicroUSD
	answered.Estimated = answered.Estimated || unusable.Estimated
	return answered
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
	a.trace(scope, "request", "attempt", attempt, "body", jsontext.Value(a.hideKeys(string(body))))
}

type nopLogger struct{}

func (nopLogger) Error(context.Context, string, ...any) {}
func (nopLogger) Info(context.Context, string, ...any)  {}
func (nopLogger) Warn(context.Context, string, ...any)  {}
