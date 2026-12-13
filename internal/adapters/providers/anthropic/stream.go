package anthropic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

var errRequestTimeout = errors.New("the request ran past its time limit")

type attemptResult struct {
	resp       domain.Response
	err        *domain.ProviderError
	errorCode  string
	retry      bool
	wait       time.Duration
	firstByte  time.Duration
	firstEvent time.Duration
	took       time.Duration
}

func (a *Adapter) Stream(ctx context.Context, req domain.Request, onText domain.OnText) (domain.Response, error) {
	auto := !a.compactionOff.Load() && (!a.autoOff || slices.ContainsFunc(view(req.Messages), holdsCompaction))
	resp, code, err := a.sendCode(ctx, req, a.streamOptions(req, auto), a.streamBetas(req, auto), onText)
	var pe *domain.ProviderError
	if err != nil && auto && !carriesOnDemandBlock(req.Messages) && errors.As(err, &pe) && compactionRejected(pe, code) {
		a.compactionOff.Store(true)
		a.trace(req.Trace, "decision", "decision", "send again without compaction", "reason", "the API endpoint rejected compaction", "status", pe.Status)
		a.logger.Warn(ctx, "the API endpoint rejected compaction; sending the request again without it", "status", pe.Status, "request_id", pe.RequestID)
		resp, _, err = a.sendCode(ctx, req, a.streamOptions(req, false), a.streamBetas(req, false), onText)
	}
	if err != nil {
		return domain.Response{}, err
	}
	if failedCompaction(resp.Message) {
		resp.Stop = domain.StopReason{Kind: domain.StopCompactionFailed, Raw: resp.Stop.Raw, Detail: resp.Stop.Detail}
	}
	if resp.Stop.Kind == domain.StopContextLimit && a.compactionOff.Load() {
		resp.Stop.Detail = rejectedDetail
	}
	resp.CompactBeforeNext = a.compactDue(req, resp.Usage)
	if resp.CompactBeforeNext {
		a.trace(req.Trace, "decision", "decision", "compact before the next request", "context_tokens", contextTokens(resp.Usage), "trigger_tokens", a.compactAt)
	}
	return resp, nil
}

func (a *Adapter) streamOptions(req domain.Request, auto bool) bodyOptions {
	return bodyOptions{cache: a.cache, effort: a.Effort(), compactAt: a.compactAt, autoEdit: auto && !carriesOnDemandBlock(req.Messages)}
}

func (a *Adapter) streamBetas(req domain.Request, auto bool) string {
	var features []string
	if a.streamOptions(req, auto).autoEdit {
		features = append(features, betaCompactAuto)
	}
	if carriesOnDemandBlock(req.Messages) {
		features = append(features, betaCompactNow)
	}
	return betaHeader(features...)
}

func (a *Adapter) send(ctx context.Context, req domain.Request, opts bodyOptions, betas string, onText domain.OnText) (domain.Response, error) {
	resp, _, err := a.sendCode(ctx, req, opts, betas, onText)
	return resp, err
}

func (a *Adapter) sendCode(ctx context.Context, req domain.Request, opts bodyOptions, betas string, onText domain.OnText) (domain.Response, string, error) {
	body, err := buildBody(req, opts)
	if err != nil {
		return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the request: " + err.Error()}
	}
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}
		}
		return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: "loading the API key from " + a.keys.Source() + ": " + err.Error()}
	}
	reqCtx, cancel := context.WithTimeoutCause(ctx, requestTimeout, errRequestTimeout)
	defer cancel()
	for attempt := 0; ; attempt++ {
		a.traceRequest(req.Trace, attempt+1, body)
		r := a.attempt(ctx, reqCtx, body, betas, key.Reveal(), req.Model, onText)
		if r.err == nil {
			a.trace(req.Trace, "response", "attempt", attempt+1, "request_id", r.resp.RequestID, "status", http.StatusOK, "first_byte_ms", r.firstByte.Milliseconds(), "first_event_ms", r.firstEvent.Milliseconds(), "duration_ms", r.took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			return r.resp, "", nil
		}
		if r.retry && r.wait > maxRetryAfter {
			r.retry = false
			r.err.Message += fmt.Sprintf("; the API asks to wait %s before trying again", r.wait.Round(time.Second))
		}
		if !r.retry || attempt >= maxRetries {
			a.trace(req.Trace, "request_failed", "attempt", attempt+1, "status", r.err.Status, "request_id", r.err.RequestID, "first_byte_ms", r.firstByte.Milliseconds(), "duration_ms", r.took.Milliseconds(), "error", r.err.Message)
			return domain.Response{}, r.errorCode, r.err
		}
		wait := backoff(attempt, r.wait)
		a.trace(req.Trace, "retry", "attempt", attempt+1, "status", r.err.Status, "request_id", r.err.RequestID, "wait_ms", wait.Milliseconds(), "error", r.err.Message)
		a.logger.Warn(ctx, "retrying the model request", "kind", r.err.Kind.String(), "status", r.err.Status, "request_id", r.err.RequestID, "wait", wait.String())
		if err := sleep(reqCtx, wait); err != nil {
			return domain.Response{}, "", waitError(ctx)
		}
	}
}

func (a *Adapter) attempt(ctx, reqCtx context.Context, body []byte, betas, key, model string, onText domain.OnText) attemptResult {
	t := &timing{start: time.Now()}
	r := a.attemptTimed(ctx, reqCtx, t, body, betas, key, model, onText)
	r.firstByte, r.firstEvent, r.took = t.firstByte, t.firstEvent, time.Since(t.start)
	return r
}

type timing struct {
	start      time.Time
	firstByte  time.Duration
	firstEvent time.Duration
}

func (a *Adapter) attemptTimed(ctx, reqCtx context.Context, t *timing, body []byte, betas, key, model string, onText domain.OnText) attemptResult {
	attemptCtx, cancelAttempt := context.WithCancel(reqCtx)
	defer cancelAttempt()
	var idle atomic.Bool
	timer := time.AfterFunc(idleTimeout, func() {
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
	httpReq.Header.Set("anthropic-beta", betas)
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")

	res, err := a.client.Do(httpReq)
	t.firstByte = time.Since(t.start)
	if err != nil {
		pe := a.interrupted(ctx, reqCtx, idle.Load(), "", err)
		return attemptResult{err: pe, retry: pe.Kind == domain.ErrorTransport}
	}
	requestID := res.Header.Get("request-id")
	defer func() {
		if err := res.Body.Close(); err != nil {
			a.logger.Warn(ctx, "closing the API response failed", "request_id", requestID, "error", err.Error())
		}
	}()
	if res.StatusCode != http.StatusOK {
		return statusFailure(res, requestID)
	}

	asm := &assembler{onText: onText}
	events := newSSEReader(&activityReader{r: res.Body, timer: timer, idle: idleTimeout})
	for !asm.stopped {
		ev, err := events.next()
		if t.firstEvent == 0 {
			t.firstEvent = time.Since(t.start)
		}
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
		pe.Message = fmt.Sprintf("no data from the API for %s", idleTimeout)
	case ctx.Err() != nil:
		pe.Kind = domain.ErrorCancelled
		pe.Message = "the request was cancelled"
	case errors.Is(context.Cause(reqCtx), errRequestTimeout):
		pe.Kind = domain.ErrorTimeout
		pe.Message = fmt.Sprintf("the request ran for more than %s", requestTimeout)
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
