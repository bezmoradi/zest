package responses

import (
	"context"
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
	responsesPath = "/responses"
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
	base          string
	keys          keyports.KeyStore
	client        *http.Client
	effort        atomic.Pointer[string]
	logger        contracts.Logger
	trace         wire.Trace
	tuning        atomic.Pointer[wire.Tuning]
	sanitizer     contracts.Sanitizer
	hideKeys      func(text string) string
	custom        bool
	refused       sync.Map
	searchRefused atomic.Bool
	listRefused   atomic.Bool
	told          sync.Map
	loaded        loadedSizes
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
	custom := cfg.Service.ownServer
	if !custom {
		defaultEndpoint, _, err := responsesEndpoint(cfg.Service.DefaultBaseURL)
		if err != nil {
			return nil, fmt.Errorf("%s provider: the default base URL is not usable: %w", cfg.Service.Name, err)
		}
		custom = endpoint != defaultEndpoint
	}
	if cfg.Effort != "" {
		if p := wire.EffortProblem(cfg.Service.Efforts, cfg.Effort); p != "" {
			return nil, fmt.Errorf("%s provider: effort %s, got %q", cfg.Service.Name, p, cfg.Effort)
		}
	}
	a := &Adapter{
		service:   cfg.Service.at(endpoint),
		server:    server,
		base:      strings.TrimSuffix(endpoint, responsesPath),
		catalogue: cfg.Catalogue,
		keys:      cfg.Keys,
		client:    &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		logger:    wire.LoggerOrSilent(cfg.Logger),
		trace:     wire.NewTrace(cfg.Tracer, cfg.HideKeys),
		sanitizer: cfg.Sanitizer,
		hideKeys:  cfg.HideKeys,
		custom:    custom,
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
	resp, err := a.exchange(ctx, req, bodyOptions{extra: []string{wire.CompactPrompt(focus)}, summarize: true}, nil)
	if err != nil {
		return domain.Response{}, err
	}
	return wire.Compacted(resp, a.service.Name, req.Model)
}

func (a *Adapter) send(ctx context.Context, req domain.Request, as format, body []byte, prompt domain.Usage, onText domain.OnText) (attemptResult, error) {
	scope := req.Trace
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}
		}
		return attemptResult{}, &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: a.keyFailure(err).Error(), Own: domain.OwnWords(err), KeyUnread: true}
	}
	reqCtx, cancel := wire.LimitRequest(ctx)
	defer cancel()
	for attempt := 1; ; attempt++ {
		a.trace.Request(scope, attempt, body)
		t := &wire.Timing{Start: time.Now()}
		r := a.attempt(ctx, reqCtx, req, as, body, prompt, key, onText, t)
		took := time.Since(t.Start)
		pe := r.err
		if pe == nil {
			r.resp.FirstChunk = t.FirstEvent
			a.trace.Write(scope, "response", "attempt", attempt, "request_id", r.resp.RequestID, "status", http.StatusOK, "first_byte_ms", t.FirstByte.Milliseconds(), "first_event_ms", t.FirstEvent.Milliseconds(), "duration_ms", took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			return r, nil
		}
		pe.Message = wire.NewKeyHider(a.hideKeys, key).Message(pe.Message)
		if note, tooLong := a.tuning.Load().AsksTooLong(r.wait); r.retry && tooLong {
			r.retry = false
			pe.Message += note
		}
		if !r.retry || attempt > a.tuning.Load().MaxRetries {
			a.trace.Write(scope, "request_failed", "attempt", attempt, "status", pe.Status, "request_id", pe.RequestID, "first_byte_ms", t.FirstByte.Milliseconds(), "duration_ms", took.Milliseconds(), "error", pe.Message)
			return attemptResult{}, pe
		}
		wait := wire.RetryWait(attempt, r.wait)
		a.trace.Write(scope, "retry", "attempt", attempt, "status", pe.Status, "request_id", pe.RequestID, "wait_ms", wait.Milliseconds(), "error", pe.Message)
		a.logger.Warn(ctx, "retrying the model request", "session", scope.SessionID, "kind", pe.Kind.String(), "status", pe.Status, "request_id", pe.RequestID, "error", pe.Message, "wait", wait.String())
		req.Waits(pe.Kind, wait)
		if stopped := wire.WaitToRetry(ctx, reqCtx, wait); stopped != nil {
			return attemptResult{}, stopped
		}
	}
}
