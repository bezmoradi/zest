package anthropic

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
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
	vs := readView(req.Messages)
	withoutIt := a.compactionOff.Load()
	auto := !withoutIt && (!a.tuning.Load().AutoCompactOff || vs.holds)
	resp, code, err := a.sendCode(ctx, req, a.streamOptions(req, auto, vs.onDemand), a.streamBetas(auto, vs.onDemand), onText)
	var pe *domain.ProviderError
	if err != nil && auto && !vs.onDemand && errors.As(err, &pe) && compactionRejected(pe, code) {
		withoutIt = true
		a.trace(req.Trace, "decision", "decision", "send again without compaction", "reason", "the API endpoint refused a request that allows compaction", "status", pe.Status)
		a.logger.Warn(ctx, "the API endpoint refused a request that allows compaction; sending it again without", "status", pe.Status, "request_id", pe.RequestID)
		resp, _, err = a.sendCode(ctx, req, a.streamOptions(req, false, vs.onDemand), a.streamBetas(false, vs.onDemand), onText)
		if err == nil {
			a.compactionOff.Store(true)
		}
	}
	if err != nil {
		if errors.As(err, &pe) && pe.DoesNotFit() && withoutIt {
			pe.Message += "; " + rejectedDetail
		}
		return domain.Response{}, err
	}
	if failedCompaction(resp.Message) {
		resp.CompactionFailed = true
		resp.Usage.Compactions = 0
	}
	if resp.Stop.Kind == domain.StopContextLimit && a.compactionOff.Load() {
		resp.Stop.Detail = rejectedDetail
	}
	resp.CompactAt = a.onDemandAt(req, vs.onDemand)
	return resp, nil
}

func (a *Adapter) streamOptions(req domain.Request, auto, onDemand bool) bodyOptions {
	return bodyOptions{cache: a.cache, effort: a.Effort(), compactAt: a.trigger(req.Model), autoEdit: auto && !onDemand}
}

func (a *Adapter) streamBetas(auto, onDemand bool) string {
	var features []string
	if auto && !onDemand {
		features = append(features, betaCompactAuto)
	}
	if onDemand {
		features = append(features, betaCompactNow)
	}
	return betaHeader(features...)
}

func (a *Adapter) send(ctx context.Context, req domain.Request, opts bodyOptions, betas string, onText domain.OnText) (domain.Response, error) {
	resp, _, err := a.sendCode(ctx, req, opts, betas, onText)
	return resp, err
}

func (a *Adapter) sendCode(ctx context.Context, req domain.Request, opts bodyOptions, betas string, onText domain.OnText) (domain.Response, string, error) {
	if problem := modelProblem(req.Model); problem != "" && !a.custom {
		return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: problem + ", so nothing was sent"}
	}
	body, err := buildBody(req, opts)
	if err != nil {
		return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the request: " + err.Error()}
	}
	toolSwitch := toolSwitchOf(req)
	if toolSwitch != domain.ToolsUnswitched {
		betas += "," + betaToolChanges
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
		r := a.attempt(ctx, reqCtx, body, betas, key, req, onText)
		if r.err == nil {
			a.trace(req.Trace, "response", "attempt", attempt+1, "request_id", r.resp.RequestID, "status", http.StatusOK, "first_byte_ms", r.firstByte.Milliseconds(), "first_event_ms", r.firstEvent.Milliseconds(), "duration_ms", r.took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			return r.resp, "", nil
		}
		r.err.ToolSwitch = toolSwitch
		r.err.Message = a.keysBeside(key).Message(r.err.Message)
		if r.retry && r.wait > maxRetryAfter {
			r.retry = false
			r.err.Message += "; the API asks to wait " + wire.WaitText(r.wait) + " before trying again"
		}
		if !r.retry || attempt >= a.tuning.Load().MaxRetries {
			a.trace(req.Trace, "request_failed", "attempt", attempt+1, "status", r.err.Status, "request_id", r.err.RequestID, "first_byte_ms", r.firstByte.Milliseconds(), "duration_ms", r.took.Milliseconds(), "error", r.err.Message)
			return domain.Response{}, r.errorCode, r.err
		}
		wait := backoff(attempt, r.wait)
		a.trace(req.Trace, "retry", "attempt", attempt+1, "status", r.err.Status, "request_id", r.err.RequestID, "wait_ms", wait.Milliseconds(), "error", r.err.Message)
		a.logger.Warn(ctx, "retrying the model request", "session", req.Trace.SessionID, "kind", r.err.Kind.String(), "status", r.err.Status, "request_id", r.err.RequestID, "error", r.err.Message, "wait", wait.String())
		req.Waits(r.err.Kind, wait)
		if err := sleep(reqCtx, wait); err != nil {
			return domain.Response{}, "", waitError(ctx)
		}
	}
}

func (a *Adapter) attempt(ctx, reqCtx context.Context, body []byte, betas string, key apiKey, req domain.Request, onText domain.OnText) attemptResult {
	t := &timing{start: time.Now()}
	r := a.attemptTimed(ctx, reqCtx, t, body, betas, key, req, onText)
	r.firstByte, r.firstEvent, r.took = t.firstByte, t.firstEvent, time.Since(t.start)
	if r.err == nil {
		r.resp.FirstChunk = t.firstEvent
	}
	return r
}

type timing struct {
	start      time.Time
	firstByte  time.Duration
	firstEvent time.Duration
}

func (a *Adapter) attemptTimed(ctx, reqCtx context.Context, t *timing, body []byte, betas string, key apiKey, req domain.Request, onText domain.OnText) attemptResult {
	attemptCtx, cancelAttempt := context.WithCancelCause(reqCtx)
	defer cancelAttempt(nil)
	var idle atomic.Bool
	timer := time.AfterFunc(idleTimeout, func() {
		idle.Store(true)
		cancelAttempt(wire.Silence{For: idleTimeout})
	})
	defer timer.Stop()

	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "creating the HTTP request: " + err.Error()}}
	}
	httpReq.Header.Set("x-api-key", key.Reveal())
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
	hidden := a.keysBeside(key)
	requestID := hidden.ServerID(res.Header.Get("request-id"))
	defer func() {
		if err := res.Body.Close(); err != nil {
			a.logger.Warn(ctx, "closing the API response failed", "request_id", requestID, "error", err.Error())
		}
	}()
	if res.StatusCode != http.StatusOK {
		return a.statusFailure(res, req.Model, requestID, hidden)
	}

	asm := &assembler{onText: onText, clean: hidden.ServerID, web: webTracker{clean: hidden.ServerID}}
	if err := asm.web.resume(req.Messages); err != nil {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "reading the waiting web calls: " + err.Error()}}
	}
	answer := bufio.NewReader(&activityReader{r: wire.NewCappedReader(res.Body), timer: timer, idle: idleTimeout})
	if note, foreign := wire.ForeignAnswer(answer, hidden, a.sanitizer.Sanitize); foreign {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorMalformedStream, Status: res.StatusCode, RequestID: requestID, Message: note, CustomEndpoint: a.custom}}
	}
	events := newSSEReader(answer)
	for !asm.stopped {
		ev, err := events.next()
		if t.firstEvent == 0 {
			t.firstEvent = time.Since(t.start)
		}
		if err == nil {
			err = asm.handle(ev)
		}
		if err != nil {
			return attemptResult{err: a.streamFailure(ctx, reqCtx, idle.Load(), asm, req.Model, requestID, onText, err)}
		}
	}
	if *asm.stopReason == "stop_sequence" {
		a.logger.Info(ctx, "the model stopped at a stop sequence", "request_id", requestID)
	}
	usage := priced(pricingModel(asm, req.Model), asm.finalUsage(len(body)))
	usage.CostMicroUSD += asm.web.cost()
	stop := asm.stop()
	stop.Raw, stop.Detail = hidden.ServerID(stop.Raw), hidden.Hide(stop.Detail)
	return attemptResult{resp: domain.Response{
		Message:   asm.message(),
		Stop:      stop,
		Usage:     usage,
		ID:        asm.id,
		RequestID: requestID,
		Model:     asm.model,
		Web:       asm.web.done,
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
		pe.Message = wire.Silence{For: idleTimeout}.Problem(cause)
	case ctx.Err() != nil:
		pe.Kind = domain.ErrorCancelled
		pe.Message = "the request was cancelled"
	case errors.Is(context.Cause(reqCtx), errRequestTimeout):
		pe.Kind = domain.ErrorTimeout
		pe.Message = fmt.Sprintf("the request ran for more than %s", requestTimeout)
	default:
		pe.Kind = domain.ErrorTransport
		pe.Message = wire.ConnectionFailure(cause)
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
	case errors.Is(cause, errEventTooLarge), errors.Is(cause, wire.ErrReplyTooLarge):
		pe = &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: cause.Error()}
	case errors.As(cause, &event):
		pe = &domain.ProviderError{Kind: kindForType(event.errType, domain.ErrorServer), Message: "the stream reported an error: " + event.Error()}
		switch {
		case pe.Kind == domain.ErrorBilling:
			pe.Message = wire.BillingProblem(pe.Message)
		case pe.Kind == domain.ErrorNotFound && wire.NamesModel(event.message, model):
			pe.Kind = domain.ErrorModelUnavailable
		}
	case errors.Is(cause, io.EOF), errors.Is(cause, io.ErrUnexpectedEOF):
		pe = &domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"}
	default:
		pe = a.interrupted(ctx, reqCtx, idle, "", cause)
	}
	pe.RequestID = requestID
	pe.StreamStarted = true
	pe.Usage = priced(pricingModel(asm, model), asm.estimatedUsage())
	pe.Usage.CostMicroUSD += asm.web.cost()
	if asm.textForwarded && onText != nil {
		onText(domain.TextDelta{Discard: true, Broken: true})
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
