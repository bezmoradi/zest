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
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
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
	model   string
	text    strings.Builder
	refusal strings.Builder
	calls   map[int]*pendingCall
	finish  string
	usage   *chunkUsage
	started bool
}

func (a *Adapter) attempt(ctx context.Context, body []byte, key string, onText domain.OnText, t *timing) (domain.Response, *domain.ProviderError, bool, time.Duration) {
	reqCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "creating the HTTP request: " + err.Error()}, false, 0
	}
	httpReq.Header.Set("authorization", "Bearer "+key)
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")
	res, err := a.client.Do(httpReq)
	t.firstByte = time.Since(t.start)
	if err != nil {
		pe := transportError(ctx, reqCtx, err, false)
		return domain.Response{}, pe, pe.Kind == domain.ErrorTransport, 0
	}
	requestID := res.Header.Get("x-request-id")
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			a.logger.Warn(ctx, "closing the API response failed", "request_id", requestID, "error", cerr.Error())
		}
	}()
	if res.StatusCode != http.StatusOK {
		pe, retry, wait := statusError(res, requestID)
		return domain.Response{}, pe, retry, wait
	}
	asm := &assembled{calls: map[int]*pendingCall{}}
	scanner := bufio.NewScanner(res.Body)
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
			break
		}
		if err := asm.add([]byte(data), onText); err != nil {
			pe := &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error(), RequestID: requestID, StreamStarted: asm.started}
			if _, ok := errors.AsType[*streamError](err); ok {
				pe.Kind = domain.ErrorServer
			}
			return domain.Response{}, pe, false, 0
		}
	}
	if err := scanner.Err(); err != nil {
		pe := transportError(ctx, reqCtx, err, asm.started)
		pe.RequestID = requestID
		return domain.Response{}, pe, false, 0
	}
	if !done {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete", RequestID: requestID, StreamStarted: asm.started}, false, 0
	}
	resp, err := asm.response(requestID)
	if err != nil {
		return domain.Response{}, &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error(), RequestID: requestID, StreamStarted: true}, false, 0
	}
	return resp, nil, false, 0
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
			s.started = true
			s.text.WriteString(*d)
			if onText != nil {
				onText(domain.TextDelta{Text: *d})
			}
		}
		if d := ch.Delta.Refusal; d != nil {
			s.refusal.WriteString(*d)
		}
		for _, tc := range ch.Delta.ToolCalls {
			s.started = true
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
	if s.usage != nil {
		cached := min(max(s.usage.PromptTokensDetails.CachedTokens, 0), s.usage.PromptTokens)
		u = domain.Usage{InputTokens: s.usage.PromptTokens - cached, CacheReadTokens: cached, OutputTokens: s.usage.CompletionTokens}
	} else {
		u.Estimated = true
	}
	return domain.Response{Message: msg, Stop: stop, Usage: priced(s.model, u), RequestID: requestID}, nil
}

func transportError(ctx, reqCtx context.Context, err error, started bool) *domain.ProviderError {
	pe := &domain.ProviderError{Kind: domain.ErrorTransport, Message: err.Error(), StreamStarted: started}
	switch {
	case ctx.Err() != nil:
		pe.Kind, pe.Message = domain.ErrorCancelled, "the request was cancelled"
	case reqCtx.Err() != nil:
		pe.Kind, pe.Message = domain.ErrorTimeout, fmt.Sprintf("the request ran for more than %s", requestTimeout)
	}
	return pe
}

func statusError(res *http.Response, requestID string) (*domain.ProviderError, bool, time.Duration) {
	raw, readErr := io.ReadAll(io.LimitReader(res.Body, maxErrorBytes))
	var body struct {
		Error apiError `json:"error"`
	}
	message := strings.TrimSpace(string(raw))
	if readErr != nil {
		message = "reading the error answer failed: " + readErr.Error()
	}
	if err := json.Unmarshal(raw, &body); err == nil && body.Error.Message != "" {
		message = body.Error.Message
	}
	pe := &domain.ProviderError{Status: res.StatusCode, RequestID: requestID, Message: message}
	retry := false
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		pe.Kind = domain.ErrorAuthentication
	case res.StatusCode == http.StatusForbidden:
		pe.Kind = domain.ErrorPermission
	case res.StatusCode == http.StatusNotFound:
		pe.Kind = domain.ErrorNotFound
	case res.StatusCode == http.StatusRequestEntityTooLarge:
		pe.Kind = domain.ErrorTooLarge
	case body.Error.Code == contextLengthExceeded:
		pe.Kind = domain.ErrorContextOverflow
	case res.StatusCode == http.StatusTooManyRequests && body.Error.Type == "insufficient_quota":
		pe.Kind = domain.ErrorBilling
	case res.StatusCode == http.StatusTooManyRequests:
		pe.Kind, retry = domain.ErrorRateLimit, true
	case res.StatusCode >= 500:
		pe.Kind, retry = domain.ErrorServer, true
	default:
		pe.Kind = domain.ErrorInvalidRequest
	}
	return pe, retry, retryAfter(res.Header)
}

func retryAfter(h http.Header) time.Duration {
	if ms, err := strconv.ParseFloat(h.Get("retry-after-ms"), 64); err == nil && ms > 0 {
		return time.Duration(ms * float64(time.Millisecond))
	}
	if s, err := strconv.ParseFloat(h.Get("retry-after"), 64); err == nil && s > 0 {
		return time.Duration(s * float64(time.Second))
	}
	return 0
}
