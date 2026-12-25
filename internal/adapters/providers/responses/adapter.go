package responses

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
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
	responsesPath  = "/responses"
	compactTask    = "Write a summary of the conversation so far, so the work can continue from the summary alone."
	compactClosing = "Answer with the summary only, as text; call no tools."
)

type Config struct {
	Service   *Service
	Catalogue *Catalogue
	BaseURL   string
	Keys      keyports.KeyStore
	Effort    string
	Logger    contracts.Logger
	Tracer    contracts.Tracer
	Tuning    wire.Tuning
	Sanitizer contracts.Sanitizer
	HideKeys  func(text string) string
}

type Adapter struct {
	service       *Service
	catalogue     *Catalogue
	server        domain.Server
	endpoint      string
	base          string
	keys          keyports.KeyStore
	client        *http.Client
	effort        atomic.Pointer[string]
	logger        contracts.Logger
	tracer        contracts.Tracer
	tuning        atomic.Pointer[wire.Tuning]
	sanitizer     contracts.Sanitizer
	hideKeys      func(text string) string
	custom        bool
	refused       sync.Map
	searchRefused atomic.Bool
	told          sync.Map
}

var _ ports.Provider = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.Service == nil {
		return nil, errors.New("responses provider: no service")
	}
	if cfg.Service.ListsModels() && cfg.Catalogue == nil {
		return nil, errors.New(cfg.Service.Name + " provider: no model catalogue")
	}
	if cfg.Keys == nil {
		return nil, errors.New(cfg.Service.Name + " provider: no key store")
	}
	if cfg.Sanitizer == nil {
		return nil, errors.New(cfg.Service.Name + " provider: no sanitizer")
	}
	if cfg.HideKeys == nil {
		return nil, errors.New(cfg.Service.Name + " provider: no way to hide keys")
	}
	endpoint, server, err := responsesEndpoint(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("%s provider: the base URL is not usable: %w", cfg.Service.Name, err)
	}
	defaultEndpoint, _, err := responsesEndpoint(cfg.Service.DefaultBaseURL)
	if err != nil {
		return nil, fmt.Errorf("%s provider: the default base URL is not usable: %w", cfg.Service.Name, err)
	}
	if cfg.Effort != "" {
		if p := wire.EffortProblem(cfg.Service.Efforts, cfg.Effort); p != "" {
			return nil, fmt.Errorf("%s provider: effort %s, got %q", cfg.Service.Name, p, cfg.Effort)
		}
	}
	a := &Adapter{
		service:   cfg.Service,
		server:    server,
		endpoint:  endpoint,
		base:      strings.TrimSuffix(endpoint, responsesPath),
		catalogue: cfg.Catalogue,
		keys:      cfg.Keys,
		client:    &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		logger:    cfg.Logger,
		tracer:    cfg.Tracer,
		sanitizer: cfg.Sanitizer,
		hideKeys:  cfg.HideKeys,
		custom:    endpoint != defaultEndpoint,
	}
	if a.logger == nil {
		a.logger = nopLogger{}
	}
	a.effort.Store(&cfg.Effort)
	if err := a.Retune(cfg.Tuning); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *Adapter) Retune(t wire.Tuning) error {
	if err := t.Validate(1); err != nil {
		return fmt.Errorf("%s provider: %w", a.service.Name, err)
	}
	a.tuning.Store(&t)
	return nil
}

func responsesEndpoint(base string) (string, domain.Server, error) {
	u, err := domain.Endpoint(base)
	if err != nil {
		return "", domain.Server{}, err
	}
	return strings.TrimSuffix(u.String(), "/") + responsesPath, domain.ServerOf(u), nil
}

func (a *Adapter) Server() domain.Server {
	return a.server
}

func (a *Adapter) Name() string {
	return a.service.Name
}

func (a *Adapter) Effort() string {
	return *a.effort.Load()
}

func (a *Adapter) SetEffort(level string) error {
	if level != "" {
		if p := wire.EffortProblem(a.service.Efforts, level); p != "" {
			return errors.New("it " + p)
		}
	}
	a.effort.Store(&level)
	return nil
}

func (a *Adapter) Stream(ctx context.Context, req domain.Request, onText domain.OnText) (domain.Response, error) {
	resp, err := a.exchange(ctx, req, bodyOptions{}, onText)
	if err != nil {
		return domain.Response{}, err
	}
	resp.CompactAt = a.CompactionTrigger(req.Model)
	facts, _ := a.known(req.Model)
	if fits := facts.window - int64(facts.longestAnswer(req.MaxOutputTokens)); fits > 0 {
		resp.CompactAt = min(resp.CompactAt, fits)
	}
	return resp, nil
}

func (a *Adapter) Compact(ctx context.Context, req domain.Request, focus string) (domain.Response, error) {
	extra := []inputMessage{{Role: "user", Content: wire.SummaryInstructions(compactTask, focus, compactClosing)}}
	resp, err := a.exchange(ctx, req, bodyOptions{extra: extra, summarize: true}, nil)
	if err != nil {
		return domain.Response{}, err
	}
	summary := strings.TrimSpace(resp.Message.Text())
	if resp.Stop.Kind != domain.StopFinished || wire.SaysNothing(summary) {
		resp.Stop = domain.StopReason{Kind: domain.StopCompactionFailed, Raw: resp.Stop.Raw, Detail: "the model wrote no summary"}
		return resp, nil
	}
	raw, err := json.Marshal(compactionData{Type: compactionMarker, Summary: summary})
	if err != nil {
		return domain.Response{}, fmt.Errorf("encoding the compaction summary: %w", err)
	}
	resp.Message = domain.Message{Role: domain.RoleAssistant, Blocks: []domain.Block{{Kind: domain.BlockOpaque, Provider: domain.ProviderData{Provider: a.service.Name, Model: req.Model, Raw: raw}}}}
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

func (a *Adapter) send(ctx context.Context, req domain.Request, body []byte, prompt domain.Usage, onText domain.OnText) (attemptResult, error) {
	scope := req.Trace
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}
		}
		return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: a.keyFailure(err).Error()}
	}
	reqCtx, cancel := context.WithTimeoutCause(ctx, requestTimeout, errRequestTimeout)
	defer cancel()
	for attempt := 1; ; attempt++ {
		a.traceRequest(scope, attempt, body)
		t := &timing{start: time.Now()}
		r := a.attempt(ctx, reqCtx, req, body, prompt, key, onText, t)
		took := time.Since(t.start)
		pe := r.err
		if pe == nil {
			r.resp.FirstChunk = t.firstEvent
			a.trace(scope, "response", "attempt", attempt, "request_id", r.resp.RequestID, "status", http.StatusOK, "first_byte_ms", t.firstByte.Milliseconds(), "first_event_ms", t.firstEvent.Milliseconds(), "duration_ms", took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			return r, nil
		}
		pe.Message = a.keysBeside(key).Message(pe.Message)
		if r.retry && r.wait > maxRetryAfter {
			r.retry = false
			pe.Message += "; the API asks to wait " + wire.WaitText(r.wait) + " before trying again"
		}
		if !r.retry || attempt > a.tuning.Load().MaxRetries || pe.StreamStarted {
			a.trace(scope, "request_failed", "attempt", attempt, "status", pe.Status, "request_id", pe.RequestID, "first_byte_ms", t.firstByte.Milliseconds(), "duration_ms", took.Milliseconds(), "error", pe.Message)
			return attemptResult{}, pe
		}
		wait := wire.RetryWait(attempt, r.wait)
		a.trace(scope, "retry", "attempt", attempt, "status", pe.Status, "request_id", pe.RequestID, "wait_ms", wait.Milliseconds(), "error", pe.Message)
		a.logger.Warn(ctx, "retrying the model request", "session", scope.SessionID, "kind", pe.Kind.String(), "status", pe.Status, "request_id", pe.RequestID, "error", pe.Message, "wait", wait.String())
		req.Waits(pe.Kind, wait)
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
