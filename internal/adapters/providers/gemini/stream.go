package gemini

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxLineBytes  = 16 << 20
	maxErrorBytes = 64 << 10
	dataPrefix    = "data:"
	doneMarker    = "[DONE]"

	keyHeader      = "x-goog-api-key"
	revisionHeader = "api-revision"
	apiRevision    = "2026-05-20"

	emptyAnswer  = "the model answered with no text and no tool call"
	brokenAnswer = "the model's tool call can't be read"
)

var errRequestTimeout = errors.New("the request ran past its time limit")

type apiKey interface {
	Reveal() string
	String() string
}

type attemptResult struct {
	resp     domain.Response
	err      *domain.ProviderError
	retry    bool
	unusable bool
	wait     time.Duration
}

func (a *Adapter) attempt(ctx, reqCtx context.Context, model string, body []byte, prompt int64, key apiKey, onText domain.OnText, t *timing) attemptResult {
	attemptCtx, cancelAttempt := context.WithCancelCause(reqCtx)
	defer cancelAttempt(nil)
	silence := wire.WatchSilence(wire.SilenceLimit, cancelAttempt)
	defer silence.Stop()
	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, a.at.interactions, bytes.NewReader(body))
	if err != nil {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "creating the HTTP request: " + err.Error()}}
	}
	httpReq.Header.Set(keyHeader, key.Reveal())
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")
	httpReq.Header.Set(revisionHeader, apiRevision)
	res, err := a.client.Do(httpReq)
	t.firstByte = time.Since(t.start)
	if err != nil {
		pe := interrupted(ctx, reqCtx, silence, err)
		return attemptResult{err: pe, retry: pe.Kind == domain.ErrorTransport}
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			a.logger.Warn(ctx, "closing the API response failed", "error", cerr.Error())
		}
	}()
	hidden := a.keysBeside(key)
	if res.StatusCode != http.StatusOK {
		return a.statusError(res, model, hidden)
	}
	ans := &answer{model: model, clean: hidden.ServerID}
	fail := func(pe *domain.ProviderError) attemptResult {
		pe.StreamStarted = true
		if !pe.DoesNotFit() {
			pe.Usage = ans.spent(prompt, time.Now())
		}
		if ans.forwarded {
			onText(domain.TextDelta{Discard: true, Broken: true})
		}
		return attemptResult{err: pe}
	}
	malformed := func(problem string) attemptResult {
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: problem})
	}
	capped := wire.NewCappedReader(res.Body)
	reader := bufio.NewReader(silence.Reader(capped))
	if note, foreign := wire.ForeignAnswer(reader, hidden, a.sanitizer.Sanitize); foreign {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorMalformedStream, Status: res.StatusCode, Message: note, CustomEndpoint: a.custom}}
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), maxLineBytes)
	sawDone := false
	for !ans.ended() && !sawDone && scanner.Scan() {
		if capped.Exhausted() {
			return malformed(wire.ErrReplyTooLarge.Error())
		}
		data, isData := bytes.CutPrefix(scanner.Bytes(), []byte(dataPrefix))
		if !isData {
			continue
		}
		data = bytes.TrimSpace(data)
		if t.firstEvent == 0 {
			t.firstEvent = time.Since(t.start)
		}
		if sawDone = string(data) == doneMarker; sawDone {
			break
		}
		if err := ans.add(data, onText); err != nil {
			return malformed(err.Error())
		}
	}
	switch err := scanner.Err(); {
	case errors.Is(err, bufio.ErrTooLong):
		return malformed(fmt.Sprintf("a stream event is larger than %d bytes", maxLineBytes))
	case errors.Is(err, wire.ErrReplyTooLarge):
		return malformed(err.Error())
	case err != nil:
		return fail(interrupted(ctx, reqCtx, silence, err))
	case !ans.ended() && sawDone:
		return malformed("the stream ended with " + doneMarker + " before its interaction.completed event")
	case !ans.ended():
		return fail(&domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"})
	}
	unusable := func(problem string) attemptResult {
		r := malformed(problem)
		r.unusable = true
		return r
	}
	switch f := ans.failure; {
	case f != nil && f.malformed():
		return unusable(brokenAnswer + " (" + f.said() + ")")
	case f != nil && !f.refused():
		return fail(f.inStream(model))
	case ans.status == statusFailed, ans.status == statusCancelled:
		return fail(failure{status: http.StatusInternalServerError, message: "the response ended with the status " + ans.status}.inStream(model))
	case ans.status == statusInProgress:
		return malformed("the stream ended while the response was still in progress")
	}
	msg, err := ans.message(ans.callsCount())
	switch {
	case errors.Is(err, errBrokenCall):
		return unusable(brokenAnswer)
	case err != nil:
		return malformed(err.Error())
	case ans.callsCount() && saysNothing(msg):
		return unusable(emptyAnswer)
	}
	stop := ans.stop(msg)
	stop.Raw, stop.Detail = hidden.ServerID(stop.Raw), hidden.Hide(stop.Detail)
	return attemptResult{resp: domain.Response{Message: msg, Stop: stop, Usage: ans.spent(prompt, time.Now()), ID: ans.id, Model: ans.model}}
}

func interrupted(ctx, reqCtx context.Context, silence *wire.SilenceWatch, cause error) *domain.ProviderError {
	pe := &domain.ProviderError{Kind: domain.ErrorTransport, Message: wire.ConnectionFailure(cause)}
	switch {
	case silence.Silent():
		pe.Message = silence.Problem(cause)
	case ctx.Err() != nil:
		pe.Kind, pe.Message = domain.ErrorCancelled, "the request was cancelled"
	case errors.Is(context.Cause(reqCtx), errRequestTimeout):
		pe.Kind, pe.Message = domain.ErrorTimeout, fmt.Sprintf("the request ran for more than %s", requestTimeout)
	}
	return pe
}

func (a *Adapter) keysBeside(key apiKey) wire.KeyHider {
	return wire.NewKeyHider(a.hideKeys, key.String())
}

func (a *Adapter) statusError(res *http.Response, model string, hidden wire.KeyHider) attemptResult {
	status := res.StatusCode
	pe := &domain.ProviderError{Status: status, CustomEndpoint: a.custom}
	if status < http.StatusBadRequest {
		pe.Kind, pe.Message = domain.ErrorMalformedStream, wire.UnexpectedStatus(res, hidden, a.sanitizer.Sanitize)
		return attemptResult{err: pe}
	}
	raw, readErr := wire.ReadBody(res.Body, maxErrorBytes)
	said, known := readError(raw)
	f := said.failure(status)
	pe.Message = f.message
	if pe.Message == "" {
		pe.Message = http.StatusText(status)
	}
	switch {
	case readErr != nil:
		pe.Message += fmt.Sprintf(" (reading the error body failed: %v)", readErr)
	case !known && len(raw) > 0:
		pe.Message += wire.ForeignBodyNote(raw, hidden, a.sanitizer.Sanitize)
	}
	if f.refused() {
		return attemptResult{resp: domain.Response{Message: domain.Message{Role: domain.RoleAssistant}, Stop: domain.StopReason{Kind: domain.StopRefused, Raw: f.code, Detail: hidden.Hide(pe.Message)}, Model: model}}
	}
	if f.malformed() {
		pe.Kind, pe.Message = domain.ErrorMalformedStream, brokenAnswer+" ("+f.said()+")"
		return attemptResult{err: pe, unusable: true}
	}
	var retry bool
	pe.Kind, retry = f.kind(model)
	switch pe.Kind {
	case domain.ErrorAuthentication:
		pe.Message = keyRefused
	case domain.ErrorBilling:
		pe.Message = wire.BillingProblem(pe.Message)
	}
	wait := wire.RetryAfter(res.Header)
	if wait == 0 {
		wait = f.wait
	}
	return attemptResult{err: pe, retry: retry, wait: wait}
}
