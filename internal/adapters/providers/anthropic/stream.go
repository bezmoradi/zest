package anthropic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

var errRequestTimeout = errors.New("the request ran past its time limit")

type attemptResult struct {
	resp  domain.Response
	err   *domain.ProviderError
	retry bool
	wait  time.Duration
}

func (a *Adapter) Stream(ctx context.Context, req domain.Request, onText domain.OnText) (domain.Response, error) {
	body, err := buildBody(req, a.effort)
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the request: " + err.Error()}
	}
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}
		}
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: "loading the API key from " + a.keys.Source() + ": " + err.Error()}
	}
	reqCtx, cancel := context.WithTimeoutCause(ctx, a.requestTimeout, errRequestTimeout)
	defer cancel()
	for attempt := 0; ; attempt++ {
		r := a.attempt(ctx, reqCtx, body, key.Reveal(), req.Model, onText)
		if r.err == nil {
			return r.resp, nil
		}
		if !r.retry || attempt >= maxRetries {
			return domain.Response{}, r.err
		}
		wait := backoff(attempt, r.wait)
		a.logger.Warn(ctx, "retrying the model request", "kind", r.err.Kind.String(), "status", r.err.Status, "request_id", r.err.RequestID, "wait", wait.String())
		if err := sleep(reqCtx, wait); err != nil {
			return domain.Response{}, waitError(ctx)
		}
	}
}

func (a *Adapter) attempt(ctx, reqCtx context.Context, body []byte, key, model string, onText domain.OnText) attemptResult {
	attemptCtx, cancelAttempt := context.WithCancel(reqCtx)
	defer cancelAttempt()
	var idle atomic.Bool
	timer := time.AfterFunc(a.idleTimeout, func() {
		idle.Store(true)
		cancelAttempt()
	})
	defer timer.Stop()

	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "creating the HTTP request: " + err.Error()}}
	}
	httpReq.Header.Set("x-api-key", key)
	httpReq.Header.Set("anthropic-version", apiVersion)
	httpReq.Header.Set("anthropic-beta", betaFeatures)
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")

	res, err := a.client.Do(httpReq)
	if err != nil {
		pe := a.interrupted(ctx, reqCtx, idle.Load(), "", err)
		return attemptResult{err: pe, retry: pe.Kind == domain.ErrorTransport}
	}
	defer func() { _ = res.Body.Close() }()
	requestID := res.Header.Get("request-id")
	if res.StatusCode != http.StatusOK {
		return statusFailure(res, requestID)
	}

	asm := &assembler{onText: onText}
	events := newSSEReader(&activityReader{r: res.Body, timer: timer, idle: a.idleTimeout})
	for !asm.stopped {
		ev, err := events.next()
		if err == nil {
			err = asm.handle(ev)
		}
		if err != nil {
			return attemptResult{err: a.streamFailure(ctx, reqCtx, idle.Load(), asm, model, requestID, onText, err)}
		}
	}
	if *asm.stopReason == "stop_sequence" {
		a.logger.Info(ctx, "the model stopped at a stop sequence", "request_id", requestID)
	}
	return attemptResult{resp: domain.Response{
		Message:   asm.message(),
		Stop:      asm.stop(),
		Usage:     priced(pricingModel(asm, model), asm.usage.usage()),
		RequestID: requestID,
	}}
}

func pricingModel(asm *assembler, requested string) string {
	if asm.model != "" {
		return asm.model
	}
	return requested
}

func (a *Adapter) interrupted(ctx, reqCtx context.Context, idle bool, requestID string, cause error) *domain.ProviderError {
	pe := &domain.ProviderError{RequestID: requestID}
	switch {
	case idle:
		pe.Kind = domain.ErrorTransport
		pe.Message = fmt.Sprintf("no data from the API for %s", a.idleTimeout)
	case ctx.Err() != nil:
		pe.Kind = domain.ErrorCancelled
		pe.Message = "the request was cancelled"
	case errors.Is(context.Cause(reqCtx), errRequestTimeout):
		pe.Kind = domain.ErrorTimeout
		pe.Message = fmt.Sprintf("the request ran for more than %s", a.requestTimeout)
	default:
		pe.Kind = domain.ErrorTransport
		pe.Message = cause.Error()
	}
	return pe
}

func (a *Adapter) streamFailure(ctx, reqCtx context.Context, idle bool, asm *assembler, model, requestID string, onText domain.OnText, cause error) *domain.ProviderError {
	var pe *domain.ProviderError
	var bad *malformedError
	var event *streamErrorEvent
	switch {
	case errors.As(cause, &bad):
		pe = &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: bad.Error()}
	case errors.Is(cause, errEventTooLarge):
		pe = &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: cause.Error()}
	case errors.As(cause, &event):
		pe = &domain.ProviderError{Kind: kindForType(event.errType, domain.ErrorServer), Message: "the stream reported an error: " + event.Error()}
	case errors.Is(cause, io.EOF), errors.Is(cause, io.ErrUnexpectedEOF):
		pe = &domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"}
	default:
		pe = a.interrupted(ctx, reqCtx, idle, "", cause)
	}
	pe.RequestID = requestID
	pe.StreamStarted = true
	pe.Usage = priced(pricingModel(asm, model), asm.estimatedUsage())
	if asm.textForwarded && onText != nil {
		onText(domain.TextDelta{Discard: true})
	}
	return pe
}

func waitError(ctx context.Context) *domain.ProviderError {
	if ctx.Err() != nil {
		return &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "the request was cancelled"}
	}
	return &domain.ProviderError{Kind: domain.ErrorTimeout, Message: "the request ran past its time limit while waiting to retry"}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

type activityReader struct {
	r     io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (r *activityReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(r.idle)
	}
	return n, err
}
