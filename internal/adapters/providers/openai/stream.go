package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxLineBytes  = 16 << 20
	maxErrorBytes = 64 << 10
	dataPrefix    = "data:"
	doneMarker    = "[DONE]"

	contextLengthExceeded = "context_length_exceeded"
)

type chunk struct {
	Model   string        `json:"model"`
	Choices []chunkChoice `json:"choices"`
	Usage   *chunkUsage   `json:"usage"`
	Error   *apiError     `json:"error"`
}

type chunkChoice struct {
	Index        int        `json:"index"`
	Delta        chunkDelta `json:"delta"`
	FinishReason *string    `json:"finish_reason"`
}

type chunkDelta struct {
	Content   *string         `json:"content"`
	Refusal   *string         `json:"refusal"`
	ToolCalls []toolCallDelta `json:"tool_calls"`
}

type toolCallDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chunkUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens     int64 `json:"cached_tokens"`
		CacheWriteTokens int64 `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    any    `json:"code"`
}

type pendingCall struct {
	id, name string
	args     strings.Builder
}

type assembled struct {
	model      string
	text       strings.Builder
	refusal    strings.Builder
	calls      map[int]*pendingCall
	finish     string
	usage      *chunkUsage
	deltaBytes int64
	forwarded  bool
}

type attemptResult struct {
	resp      domain.Response
	reasoning int64
	err       *domain.ProviderError
	retry     bool
	wait      time.Duration
}

var errRequestTimeout = errors.New("the request ran past its time limit")

func (a *Adapter) attempt(ctx, reqCtx context.Context, model string, body []byte, key string, onText domain.OnText, t *timing) attemptResult {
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
	httpReq.Header.Set("authorization", "Bearer "+key)
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")
	res, err := a.client.Do(httpReq)
	t.firstByte = time.Since(t.start)
	if err != nil {
		pe := interrupted(ctx, reqCtx, idle.Load(), err)
		return attemptResult{err: pe, retry: pe.Kind == domain.ErrorTransport}
	}
	requestID := res.Header.Get("x-request-id")
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			a.logger.Warn(ctx, "closing the API response failed", "request_id", requestID, "error", cerr.Error())
		}
	}()
	if res.StatusCode != http.StatusOK {
		return statusError(res, requestID)
	}
	asm := &assembled{calls: map[int]*pendingCall{}}
	fail := func(pe *domain.ProviderError) attemptResult {
		pe.RequestID = requestID
		pe.StreamStarted = true
		if asm.model != "" {
			model = asm.model
		}
		pe.Usage = priced(model, asm.estimatedUsage(body), 0)
		if asm.forwarded && onText != nil {
			onText(domain.TextDelta{Discard: true})
		}
		return attemptResult{err: pe}
	}
	scanner := bufio.NewScanner(&activityReader{r: res.Body, timer: timer, idle: idleTimeout})
	scanner.Buffer(make([]byte, 64<<10), maxLineBytes)
	done := false
	for !done && scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, dataPrefix) {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, dataPrefix))
		if t.firstEvent == 0 {
			t.firstEvent = time.Since(t.start)
		}
		if data == doneMarker {
			done = true
			continue
		}
		if err := asm.add([]byte(data), onText); err != nil {
			pe := &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error()}
			if _, ok := errors.AsType[*streamError](err); ok {
				pe.Kind = domain.ErrorServer
			}
			return fail(pe)
		}
	}
	switch err := scanner.Err(); {
	case errors.Is(err, bufio.ErrTooLong):
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: fmt.Sprintf("a stream event is larger than %d bytes", maxLineBytes)})
	case err != nil:
		return fail(interrupted(ctx, reqCtx, idle.Load(), err))
	case !done:
		return fail(&domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"})
	}
	resp, err := asm.response(requestID)
	if err != nil {
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error()})
	}
	var reasoning int64
	if asm.usage != nil {
		reasoning = min(max(asm.usage.CompletionTokensDetails.ReasoningTokens, 0), asm.usage.CompletionTokens)
	}
	return attemptResult{resp: resp, reasoning: reasoning}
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

type streamError struct {
	msg string
}

func (e *streamError) Error() string {
	return "the stream reported an error: " + e.msg
}

func (s *assembled) add(data []byte, onText domain.OnText) error {
	var c chunk
	if err := json.Unmarshal(data, &c); err != nil {
		return fmt.Errorf("a stream event isn't valid JSON: %w", err)
	}
	if c.Error != nil {
		return &streamError{msg: c.Error.Message}
	}
	if c.Model != "" {
		s.model = c.Model
	}
	if c.Usage != nil {
		s.usage = c.Usage
	}
	for _, ch := range c.Choices {
		if ch.Index != 0 {
			return fmt.Errorf("the stream sent choice %d; Zest asks for one", ch.Index)
		}
		if d := ch.Delta.Content; d != nil && *d != "" {
			s.deltaBytes += int64(len(*d))
			s.text.WriteString(*d)
			if onText != nil {
				s.forwarded = true
				onText(domain.TextDelta{Text: *d})
			}
		}
		if d := ch.Delta.Refusal; d != nil {
			s.refusal.WriteString(*d)
		}
		for _, tc := range ch.Delta.ToolCalls {
			s.deltaBytes += int64(len(tc.Function.Name) + len(tc.Function.Arguments))
			p, ok := s.calls[tc.Index]
			if !ok {
				p = &pendingCall{}
				s.calls[tc.Index] = p
			}
			if tc.ID != "" {
				p.id = tc.ID
			}
			if tc.Function.Name != "" {
				p.name += tc.Function.Name
			}
			p.args.WriteString(tc.Function.Arguments)
		}
		if ch.FinishReason != nil && *ch.FinishReason != "" {
			s.finish = *ch.FinishReason
		}
	}
	return nil
}

func (s *assembled) response(requestID string) (domain.Response, error) {
	msg := domain.Message{Role: domain.RoleAssistant}
	if s.text.Len() > 0 {
		msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockText, Text: s.text.String()})
	}
	indexes := make([]int, 0, len(s.calls))
	for i := range s.calls {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	for _, i := range indexes {
		p := s.calls[i]
		if p.id == "" || p.name == "" {
			return domain.Response{}, fmt.Errorf("tool call %d came without its ID or name", i)
		}
		args := p.args.String()
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockToolCall, ToolCall: domain.ToolCall{ID: p.id, Name: p.name, Input: []byte(args)}})
	}
	if s.finish == "" {
		return domain.Response{}, errors.New("the stream ended without a finish reason")
	}
	stop := domain.StopReason{Raw: s.finish}
	switch s.finish {
	case "stop":
		stop.Kind = domain.StopFinished
	case "tool_calls":
		stop.Kind = domain.StopToolUse
	case "length":
		stop.Kind = domain.StopOutputLimit
	case "content_filter":
		stop.Kind, stop.Detail = domain.StopRefused, strings.TrimSpace(s.refusal.String())
	default:
		stop.Kind = domain.StopUnexpected
	}
	if s.refusal.Len() > 0 && stop.Kind == domain.StopFinished {
		stop.Kind, stop.Detail = domain.StopRefused, s.refusal.String()
	}
	var u domain.Usage
	var written int64
	if s.usage != nil {
		cached := min(max(s.usage.PromptTokensDetails.CachedTokens, 0), s.usage.PromptTokens)
		u = domain.Usage{InputTokens: s.usage.PromptTokens - cached, CacheReadTokens: cached, OutputTokens: s.usage.CompletionTokens}
		written = min(max(s.usage.PromptTokensDetails.CacheWriteTokens, 0), u.InputTokens)
	} else {
		u.Estimated = true
	}
	return domain.Response{Message: msg, Stop: stop, Usage: priced(s.model, u, written), RequestID: requestID}, nil
}

func (s *assembled) estimatedUsage(body []byte) domain.Usage {
	return domain.Usage{InputTokens: int64(len(body)+3) / 4, OutputTokens: (s.deltaBytes + 3) / 4, Estimated: true}
}

func interrupted(ctx, reqCtx context.Context, idle bool, cause error) *domain.ProviderError {
	pe := &domain.ProviderError{Kind: domain.ErrorTransport, Message: cause.Error()}
	switch {
	case idle:
		pe.Message = fmt.Sprintf("no data from the API for %s", idleTimeout)
	case ctx.Err() != nil:
		pe.Kind, pe.Message = domain.ErrorCancelled, "the request was cancelled"
	case errors.Is(context.Cause(reqCtx), errRequestTimeout):
		pe.Kind, pe.Message = domain.ErrorTimeout, fmt.Sprintf("the request ran for more than %s", requestTimeout)
	}
	return pe
}

func statusError(res *http.Response, requestID string) attemptResult {
	raw, readErr := io.ReadAll(io.LimitReader(res.Body, maxErrorBytes))
	var body struct {
		Error apiError `json:"error"`
	}
	status := res.StatusCode
	message := http.StatusText(status)
	switch {
	case readErr != nil:
		message += fmt.Sprintf(" (reading the error body failed: %v)", readErr)
	case json.Unmarshal(raw, &body) == nil && body.Error.Message != "":
		message = body.Error.Message
	case len(raw) > 0:
		message += " (the body isn't the API's error format)"
	}
	pe := &domain.ProviderError{Status: status, RequestID: requestID, Message: message}
	retry := false
	switch {
	case status == http.StatusUnauthorized:
		pe.Kind, pe.Message = domain.ErrorAuthentication, "the API refused the API key"
	case status == http.StatusForbidden:
		pe.Kind = domain.ErrorPermission
	case status == http.StatusNotFound:
		pe.Kind = domain.ErrorNotFound
	case status == http.StatusRequestEntityTooLarge:
		pe.Kind = domain.ErrorTooLarge
	case body.Error.Code == contextLengthExceeded:
		pe.Kind = domain.ErrorContextOverflow
	case status == http.StatusTooManyRequests && body.Error.Type == "insufficient_quota":
		pe.Kind = domain.ErrorBilling
	case status == http.StatusTooManyRequests:
		pe.Kind, retry = domain.ErrorRateLimit, true
	case status == http.StatusRequestTimeout || status == http.StatusConflict:
		pe.Kind, retry = domain.ErrorServer, true
	case status >= 500:
		pe.Kind, retry = domain.ErrorServer, true
	default:
		pe.Kind = domain.ErrorInvalidRequest
	}
	switch res.Header.Get("x-should-retry") {
	case "true":
		retry = true
	case "false":
		retry = false
	}
	if status >= 300 && status < 400 {
		pe.Message = "the API answered with a redirect, which Zest doesn't follow"
	}
	return attemptResult{err: pe, retry: retry, wait: retryAfter(res.Header)}
}

func retryAfter(h http.Header) time.Duration {
	if ms, err := strconv.ParseFloat(h.Get("retry-after-ms"), 64); err == nil && ms > 0 {
		return time.Duration(ms * float64(time.Millisecond))
	}
	v := h.Get("retry-after")
	if secs, err := strconv.ParseFloat(v, 64); err == nil && secs > 0 {
		return time.Duration(secs * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}
