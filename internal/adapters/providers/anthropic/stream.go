package anthropic

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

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
	opts := a.streamOptions(req, auto, vs.onDemand)
	resp, code, err := a.exchange(ctx, req, opts, onText)
	var pe *domain.ProviderError
	if err != nil && auto && !vs.onDemand && errors.As(err, &pe) && compactionRejected(pe, code) {
		withoutIt = true
		a.trace.Write(req.Trace, "decision", "decision", "send again without compaction", "reason", "the API endpoint refused a request that allows compaction", "status", pe.Status)
		a.logger.Warn(ctx, "the API endpoint refused a request that allows compaction; sending it again without", "status", pe.Status, "request_id", pe.RequestID)
		again := a.streamOptions(req, false, vs.onDemand)
		again.withoutCompaction, again.without = true, opts.without
		resp, _, err = a.exchange(ctx, req, again, onText)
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
		if resp.Stop.Kind == domain.StopCompacted || (req.PauseCompacted && resp.Stop.Kind == domain.StopRefused) {
			resp.Stop.Kind = domain.StopCompactionFailed
		}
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
	cache := a.cacheFor(req)
	return bodyOptions{system: cache, messages: cache, compactAt: a.trigger(req.Model), autoEdit: auto && !onDemand, without: map[string]bool{}}
}

func (a *Adapter) sendCode(ctx context.Context, req domain.Request, opts bodyOptions, betas string, onText domain.OnText) (domain.Response, string, error) {
	if problem := ModelProblem(req.Model); problem != "" && !a.custom {
		return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorModelUnavailable, Message: problem + ", so nothing was sent"}
	}
	body, err := buildBody(req, opts)
	if err != nil {
		return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the request: " + err.Error()}
	}
	switched := planTools(req, opts).switched()
	key, err := a.keys.Load(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while loading the API key"}
		}
		return domain.Response{}, "", &domain.ProviderError{Kind: domain.ErrorAuthentication, Message: "loading the API key from " + a.keys.Source() + ": " + err.Error(), Own: domain.OwnWords(err), KeyUnread: true}
	}
	reqCtx, cancel := wire.LimitRequest(ctx)
	defer cancel()
	for attempt := 0; ; attempt++ {
		a.trace.Request(req.Trace, attempt+1, body)
		r := a.attempt(ctx, reqCtx, body, betas, key, req, onText)
		if r.err == nil {
			a.trace.Write(req.Trace, "response", "attempt", attempt+1, "request_id", r.resp.RequestID, "status", http.StatusOK, "first_byte_ms", r.firstByte.Milliseconds(), "first_event_ms", r.firstEvent.Milliseconds(), "duration_ms", r.took.Milliseconds(), "stop", r.resp.Stop.Raw, "input_tokens", r.resp.Usage.InputTokens, "output_tokens", r.resp.Usage.OutputTokens)
			return r.resp, "", nil
		}
		r.err.ToolsSwitched = switched
		r.err.Message = wire.NewKeyHider(a.hideKeys, key).Message(r.err.Message)
		if note, tooLong := a.tuning.Load().AsksTooLong(r.wait); r.retry && tooLong {
			r.retry = false
			r.err.Message += note
		}
		if !r.retry || attempt >= a.tuning.Load().MaxRetries {
			a.trace.Write(req.Trace, "request_failed", "attempt", attempt+1, "status", r.err.Status, "request_id", r.err.RequestID, "first_byte_ms", r.firstByte.Milliseconds(), "duration_ms", r.took.Milliseconds(), "error", r.err.Message)
			return domain.Response{}, r.errorCode, r.err
		}
		wait := wire.RetryWait(attempt+1, r.wait)
		a.trace.Write(req.Trace, "retry", "attempt", attempt+1, "status", r.err.Status, "request_id", r.err.RequestID, "wait_ms", wait.Milliseconds(), "error", r.err.Message)
		a.logger.Warn(ctx, "retrying the model request", "session", req.Trace.SessionID, "kind", r.err.Kind.String(), "status", r.err.Status, "request_id", r.err.RequestID, "error", r.err.Message, "wait", wait.String())
		req.Waits(r.err.Kind, wait)
		if stopped := wire.WaitToRetry(ctx, reqCtx, wait); stopped != nil {
			return domain.Response{}, "", stopped
		}
	}
}

func (a *Adapter) attempt(ctx, reqCtx context.Context, body []byte, betas string, key wire.Key, req domain.Request, onText domain.OnText) attemptResult {
	t := &wire.Timing{Start: time.Now()}
	r := a.attemptTimed(ctx, reqCtx, t, body, betas, key, req, onText)
	r.firstByte, r.firstEvent, r.took = t.FirstByte, t.FirstEvent, time.Since(t.Start)
	if r.err == nil {
		r.resp.FirstChunk = t.FirstEvent
	}
	return r
}

func (a *Adapter) attemptTimed(ctx, reqCtx context.Context, t *wire.Timing, body []byte, betas string, key wire.Key, req domain.Request, onText domain.OnText) attemptResult {
	attemptCtx, cancelAttempt := context.WithCancelCause(reqCtx)
	defer cancelAttempt(nil)
	silence := wire.WatchSilence(a.tuning.Load().SilenceTimeout, cancelAttempt)
	defer silence.Stop()

	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "creating the HTTP request: " + err.Error()}}
	}
	httpReq.Header.Set("x-api-key", key.Reveal())
	httpReq.Header.Set("anthropic-version", apiVersion)
	if betas != "" {
		httpReq.Header.Set("anthropic-beta", betas)
	}
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")

	res, err := a.client.Do(httpReq)
	t.FirstByte = time.Since(t.Start)
	if err != nil {
		pe := wire.Interrupted(ctx, reqCtx, silence, err)
		return attemptResult{err: pe, retry: pe.Kind == domain.ErrorTransport}
	}
	hidden := wire.NewKeyHider(a.hideKeys, key)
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
	answer := bufio.NewReader(silence.Reader(wire.NewCappedReader(res.Body)))
	if note, foreign := wire.ForeignAnswer(answer, hidden, a.sanitizer.Sanitize); foreign {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorMalformedStream, Status: res.StatusCode, RequestID: requestID, Message: note, CustomEndpoint: a.custom}}
	}
	events := newSSEReader(answer)
	for !asm.stopped {
		ev, err := events.next()
		if t.FirstEvent == 0 {
			t.FirstEvent = time.Since(t.Start)
		}
		if err == nil {
			err = asm.handle(ev)
		}
		if err != nil {
			return attemptResult{err: a.streamFailure(ctx, reqCtx, silence, asm, req.Model, requestID, onText, err)}
		}
	}
	if *asm.stopReason == "stop_sequence" {
		a.logger.Info(ctx, "the model stopped at a stop sequence", "request_id", requestID)
	}
	usage := asm.finalUsage(pricingModel(asm, req.Model), func() int64 { return promptTokens(req, body) })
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

func (a *Adapter) streamFailure(ctx, reqCtx context.Context, silence *wire.SilenceWatch, asm *assembler, model, requestID string, onText domain.OnText, cause error) *domain.ProviderError {
	var pe *domain.ProviderError
	var bad *malformedError
	var event *streamErrorEvent
	switch {
	case errors.As(cause, &bad):
		pe = &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: bad.Error()}
	case errors.Is(cause, wire.ErrEventTooLarge), errors.Is(cause, wire.ErrReplyTooLarge):
		pe = &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: cause.Error()}
	case errors.As(cause, &event):
		pe = &domain.ProviderError{Kind: kindForType(event.errType, domain.ErrorServer), Message: "the stream reported an error: " + event.Error()}
		switch {
		case saysSpendLimit(event.errType, event.code, event.message):
			pe.Kind, pe.Message = domain.ErrorSpendLimit, wire.InPlainWords(domain.ErrorSpendLimit, pe.Message)
		case pe.Kind == domain.ErrorNotFound && wire.NamesModel(event.message, model):
			pe.Kind = domain.ErrorModelUnavailable
		default:
			pe.Message = wire.InPlainWords(pe.Kind, pe.Message)
		}
	case errors.Is(cause, io.EOF), errors.Is(cause, io.ErrUnexpectedEOF):
		pe = &domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"}
	default:
		pe = wire.Interrupted(ctx, reqCtx, silence, cause)
	}
	pe.RequestID = requestID
	a.tuning.Load().MarkBroken(pe)
	pe.Usage = asm.estimatedUsage(pricingModel(asm, model))
	pe.Usage.CostMicroUSD += asm.web.cost()
	if asm.textForwarded && onText != nil {
		onText(domain.TextDelta{Discard: true, Broken: true})
	}
	return pe
}
