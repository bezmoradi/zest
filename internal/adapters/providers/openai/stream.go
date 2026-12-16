package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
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

type streamEvent struct {
	Type     string       `json:"type"`
	Delta    string       `json:"delta"`
	Response *apiResponse `json:"response"`
	Message  string       `json:"message"`
	Code     string       `json:"code"`
}

type apiResponse struct {
	Model             string           `json:"model"`
	Output            []jsontext.Value `json:"output"`
	Error             *apiError        `json:"error"`
	Usage             *apiUsage        `json:"usage"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
}

type outputItem struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
}

type apiUsage struct {
	InputTokens        int64 `json:"input_tokens"`
	OutputTokens       int64 `json:"output_tokens"`
	InputTokensDetails struct {
		CachedTokens     int64 `json:"cached_tokens"`
		CacheWriteTokens int64 `json:"cache_write_tokens"`
	} `json:"input_tokens_details"`
}

type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    string `json:"code"`
}

type assembled struct {
	model      string
	terminal   string
	result     *apiResponse
	deltaBytes int64
	forwarded  bool
}

type attemptResult struct {
	resp  domain.Response
	err   *domain.ProviderError
	retry bool
	wait  time.Duration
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
	asm := &assembled{model: model}
	fail := func(pe *domain.ProviderError) attemptResult {
		pe.RequestID = requestID
		pe.StreamStarted = true
		if asm.result != nil && asm.result.Usage != nil {
			pe.Usage = asm.result.Usage.priced(asm.model)
		} else {
			pe.Usage = priced(asm.model, asm.estimatedUsage(body), 0)
		}
		if asm.forwarded && onText != nil {
			onText(domain.TextDelta{Discard: true})
		}
		return attemptResult{err: pe}
	}
	scanner := bufio.NewScanner(&activityReader{r: res.Body, timer: timer, idle: idleTimeout})
	scanner.Buffer(make([]byte, 64<<10), maxLineBytes)
	for asm.terminal == "" && scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, dataPrefix) {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, dataPrefix))
		if t.firstEvent == 0 {
			t.firstEvent = time.Since(t.start)
		}
		if data == doneMarker {
			break
		}
		if pe := asm.add([]byte(data), onText); pe != nil {
			return fail(pe)
		}
	}
	switch err := scanner.Err(); {
	case errors.Is(err, bufio.ErrTooLong):
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: fmt.Sprintf("a stream event is larger than %d bytes", maxLineBytes)})
	case err != nil:
		return fail(interrupted(ctx, reqCtx, idle.Load(), err))
	case asm.terminal == "":
		return fail(&domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"})
	}
	resp, err := asm.response(requestID)
	if err != nil {
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error()})
	}
	return attemptResult{resp: resp}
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

func (s *assembled) add(data []byte, onText domain.OnText) *domain.ProviderError {
	var event streamEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: fmt.Sprintf("a stream event isn't valid JSON: %v", err)}
	}
	if event.Response != nil && event.Response.Model != "" {
		s.model = event.Response.Model
	}
	switch event.Type {
	case "response.output_text.delta":
		s.deltaBytes += int64(len(event.Delta))
		if onText != nil && event.Delta != "" {
			s.forwarded = true
			onText(domain.TextDelta{Text: event.Delta})
		}
	case "response.function_call_arguments.delta", "response.refusal.delta":
		s.deltaBytes += int64(len(event.Delta))
	case "response.completed", "response.incomplete", "response.failed":
		if event.Response == nil {
			return &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "a terminal stream event is missing its response"}
		}
		s.terminal, s.result = event.Type, event.Response
		if event.Type == "response.failed" {
			if e := s.result.Error; e != nil {
				return streamFailure(e.Code, e.Message)
			}
			return streamFailure("", "the response failed")
		}
	case "error":
		return streamFailure(event.Code, event.Message)
	}
	return nil
}

func streamFailure(code string, message string) *domain.ProviderError {
	kind := domain.ErrorServer
	if code == contextLengthExceeded {
		kind = domain.ErrorContextOverflow
	}
	return &domain.ProviderError{Kind: kind, Message: "the stream reported an error: " + message}
}

func (s *assembled) response(requestID string) (domain.Response, error) {
	msg := domain.Message{Role: domain.RoleAssistant}
	var refusal strings.Builder
	hasCalls := false
	for _, raw := range s.result.Output {
		var item outputItem
		if err := json.Unmarshal(raw, &item); err != nil {
			return domain.Response{}, fmt.Errorf("decoding a response item: %w", err)
		}
		provider := domain.ProviderData{Provider: Name, Raw: raw}
		switch item.Type {
		case "reasoning":
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockOpaque, Provider: provider})
		case "message":
			var text strings.Builder
			for _, part := range item.Content {
				switch part.Type {
				case "output_text":
					text.WriteString(part.Text)
				case "refusal":
					refusal.WriteString(part.Refusal)
				}
			}
			if text.Len() > 0 {
				msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockText, Text: text.String(), Provider: provider})
			} else if len(item.Content) > 0 {
				msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockOpaque, Provider: provider})
			}
		case "function_call":
			if s.terminal != "response.completed" {
				continue
			}
			if item.CallID == "" || item.Name == "" {
				return domain.Response{}, errors.New("a tool call came without its call ID or name")
			}
			hasCalls = true
			args := item.Arguments
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockToolCall, Provider: provider, ToolCall: domain.ToolCall{
				ID: item.CallID, Name: item.Name, Input: []byte(args),
			}})
		}
	}
	stop := domain.StopReason{Kind: domain.StopFinished, Raw: "completed"}
	if s.terminal == "response.incomplete" {
		stop.Raw = s.result.IncompleteDetails.Reason
		switch stop.Raw {
		case "max_output_tokens":
			stop.Kind = domain.StopOutputLimit
		case "content_filter":
			stop.Kind, stop.Detail = domain.StopRefused, refusal.String()
		default:
			stop.Kind, stop.Detail = domain.StopUnexpected, "the response was incomplete"
		}
	} else if hasCalls {
		stop.Kind = domain.StopToolUse
	} else if refusal.Len() > 0 {
		stop.Kind, stop.Detail = domain.StopRefused, refusal.String()
	}
	return domain.Response{Message: msg, Stop: stop, Usage: s.result.Usage.priced(s.model), RequestID: requestID}, nil
}

func (u *apiUsage) priced(model string) domain.Usage {
	if u == nil {
		return priced(model, domain.Usage{Estimated: true}, 0)
	}
	cached := min(max(u.InputTokensDetails.CachedTokens, 0), u.InputTokens)
	usage := domain.Usage{InputTokens: u.InputTokens - cached, CacheReadTokens: cached, OutputTokens: u.OutputTokens}
	return priced(model, usage, u.InputTokensDetails.CacheWriteTokens)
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
