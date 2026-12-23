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
	"strings"
	"sync/atomic"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxLineBytes  = 16 << 20
	maxErrorBytes = 64 << 10
	dataPrefix    = "data:"
	doneMarker    = "[DONE]"

	contextLengthExceeded = "context_length_exceeded"
	stringAboveMaxLength  = "string_above_max_length"
	stringTooLong         = "string too long"
	insufficientQuota     = "insufficient_quota"
	modelNotFound         = "model_not_found"
	modelParam            = "model"
	webSearchMicroUSD     = 10_000
	webSearchItem         = "web_search_call"
	messageItem           = "message"
	reasoningItem         = "reasoning"
)

type streamEvent struct {
	Type     string       `json:"type"`
	Delta    string       `json:"delta"`
	Item     outputItem   `json:"item"`
	Response *apiResponse `json:"response"`
	Message  string       `json:"message"`
	Code     string       `json:"code"`
}

type apiResponse struct {
	ID                string           `json:"id"`
	Model             string           `json:"model"`
	Output            []jsontext.Value `json:"output"`
	Error             *apiError        `json:"error"`
	Usage             *apiUsage        `json:"usage"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
}

type outputItem struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Status string `json:"status"`
	Action struct {
		Type  string `json:"type"`
		Query string `json:"query"`
	} `json:"action"`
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
	OutputTokensDetails struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    string `json:"code"`
	Param   any    `json:"param"`
}

type assembled struct {
	model      string
	clean      func(id string) string
	terminal   string
	result     *apiResponse
	deltaBytes int64
	forwarded  bool
	webSent    map[string]bool
}

type attemptResult struct {
	resp  domain.Response
	err   *domain.ProviderError
	retry bool
	wait  time.Duration
}

var errRequestTimeout = errors.New("the request ran past its time limit")

func (a *Adapter) attempt(ctx, reqCtx context.Context, model string, body []byte, key apiKey, onText domain.OnText, t *timing) attemptResult {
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
	httpReq.Header.Set("authorization", "Bearer "+key.Reveal())
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")
	res, err := a.client.Do(httpReq)
	t.firstByte = time.Since(t.start)
	if err != nil {
		pe := interrupted(ctx, reqCtx, idle.Load(), err)
		return attemptResult{err: pe, retry: pe.Kind == domain.ErrorTransport}
	}
	hidden := a.keysBeside(key)
	requestID := hidden.ServerID(res.Header.Get("x-request-id"))
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			a.logger.Warn(ctx, "closing the API response failed", "request_id", requestID, "error", cerr.Error())
		}
	}()
	if res.StatusCode != http.StatusOK {
		return a.statusError(res, model, requestID, hidden)
	}
	asm := &assembled{model: model, clean: hidden.ServerID}
	fail := func(pe *domain.ProviderError) attemptResult {
		pe.RequestID = requestID
		pe.StreamStarted = true
		if !pe.DoesNotFit() {
			pe.Usage = asm.usage(body)
		}
		if asm.forwarded && onText != nil {
			onText(domain.TextDelta{Discard: true, Broken: true})
		}
		return attemptResult{err: pe}
	}
	capped := wire.NewCappedReader(res.Body)
	answer := bufio.NewReader(&activityReader{r: capped, timer: timer, idle: idleTimeout})
	if note, foreign := wire.ForeignAnswer(answer, hidden, a.sanitizer.Sanitize); foreign {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorMalformedStream, Status: res.StatusCode, RequestID: requestID, Message: note, CustomEndpoint: a.custom}}
	}
	scanner := bufio.NewScanner(answer)
	scanner.Buffer(make([]byte, 64<<10), maxLineBytes)
	sawDone := false
	for asm.terminal == "" && scanner.Scan() {
		if capped.Exhausted() {
			return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: wire.ErrReplyTooLarge.Error()})
		}
		data, isData := bytes.CutPrefix(scanner.Bytes(), []byte(dataPrefix))
		if !isData {
			continue
		}
		data = bytes.TrimSpace(data)
		if t.firstEvent == 0 {
			t.firstEvent = time.Since(t.start)
		}
		if string(data) == doneMarker {
			sawDone = true
			break
		}
		if pe := asm.add(data, onText); pe != nil {
			return fail(pe)
		}
	}
	switch err := scanner.Err(); {
	case errors.Is(err, bufio.ErrTooLong):
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: fmt.Sprintf("a stream event is larger than %d bytes", maxLineBytes)})
	case errors.Is(err, wire.ErrReplyTooLarge):
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error()})
	case err != nil:
		return fail(interrupted(ctx, reqCtx, idle.Load(), err))
	case asm.terminal == "" && sawDone:
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "the stream ended with " + doneMarker + " before its response.completed event"})
	case asm.terminal == "":
		return fail(&domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"})
	}
	resp, err := asm.response(requestID, body)
	if err != nil {
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error()})
	}
	if detail := hidden.Hide(resp.Stop.Detail); detail != resp.Stop.Detail {
		resp.Stop.Detail = detail
		resp.Message.Blocks = withHiddenRefusal(resp.Message.Blocks, detail)
	}
	resp.Stop.Raw = hidden.ServerID(resp.Stop.Raw)
	for _, call := range resp.Web {
		asm.forwardWeb(call, onText)
	}
	return attemptResult{resp: resp}
}

func withHiddenRefusal(blocks []domain.Block, refusal string) []domain.Block {
	var kept []domain.Block
	for _, b := range blocks {
		var item outputItem
		if json.Unmarshal(b.Provider.Raw, &item) == nil && item.Type == messageItem {
			b.Provider = domain.ProviderData{}
		}
		if b.Kind != domain.BlockOpaque || len(b.Provider.Raw) > 0 {
			kept = append(kept, b)
		}
	}
	return append(kept, domain.Block{Kind: domain.BlockText, Text: refusal})
}

func (s *assembled) forwardWeb(call domain.WebCall, onText domain.OnText) {
	if onText == nil || s.webSent[call.ID] {
		return
	}
	if s.webSent == nil {
		s.webSent = map[string]bool{}
	}
	s.webSent[call.ID] = true
	onText(domain.TextDelta{Web: call})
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
		return &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "a stream event can't be read: " + wire.JSONProblem(err)}
	}
	if event.Response != nil && event.Response.Model != "" {
		s.model = s.clean(event.Response.Model)
	}
	switch event.Type {
	case "response.output_text.delta":
		s.deltaBytes += int64(len(event.Delta))
		if onText != nil && event.Delta != "" {
			s.forwarded = true
			onText(domain.TextDelta{Text: event.Delta})
		}
	case "response.output_item.done":
		if event.Item.Type != messageItem && onText != nil {
			onText(domain.TextDelta{Apart: true})
		}
		if event.Item.Type != webSearchItem {
			break
		}
		if call, ok := webCall(event.Item); ok {
			s.forwardWeb(call, onText)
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

var kindsByCode = map[string]domain.ErrorKind{
	contextLengthExceeded:            domain.ErrorContextOverflow,
	stringAboveMaxLength:             domain.ErrorTooLarge,
	insufficientQuota:                domain.ErrorBilling,
	"billing_hard_limit_reached":     domain.ErrorBilling,
	"rate_limit_exceeded":            domain.ErrorRateLimit,
	"invalid_api_key":                domain.ErrorAuthentication,
	modelNotFound:                    domain.ErrorModelUnavailable,
	"invalid_prompt":                 domain.ErrorInvalidRequest,
	"invalid_image":                  domain.ErrorInvalidRequest,
	"invalid_image_format":           domain.ErrorInvalidRequest,
	"invalid_base64_image":           domain.ErrorInvalidRequest,
	"invalid_image_mode":             domain.ErrorInvalidRequest,
	"image_too_large":                domain.ErrorInvalidRequest,
	"image_too_small":                domain.ErrorInvalidRequest,
	"image_file_too_large":           domain.ErrorInvalidRequest,
	"image_parse_error":              domain.ErrorInvalidRequest,
	"image_content_policy_violation": domain.ErrorInvalidRequest,
	"unsupported_image_media_type":   domain.ErrorInvalidRequest,
	"empty_image_file":               domain.ErrorInvalidRequest,
}

func streamFailure(code string, message string) *domain.ProviderError {
	kind, named := kindsByCode[code]
	switch {
	case named:
	case tooLong(code, message):
		kind = domain.ErrorTooLarge
	default:
		kind = domain.ErrorServer
	}
	reason := strings.TrimSpace(message)
	switch {
	case reason == "" && code == "":
		reason = "no reason given"
	case reason == "":
		reason = code
	case code != "":
		reason = code + ": " + reason
	}
	said := "the stream reported an error: " + reason
	if kind == domain.ErrorBilling {
		said = wire.BillingProblem(said)
	}
	return &domain.ProviderError{Kind: kind, Message: said}
}

func cannotPay(status int, e apiError) bool {
	return status == http.StatusPaymentRequired || e.Type == insufficientQuota || kindsByCode[e.Code] == domain.ErrorBilling
}

func missingModel(status int, e apiError, model string) bool {
	switch {
	case e.Code == modelNotFound:
		return true
	case status != http.StatusNotFound:
		return false
	case e.Param != nil:
		return e.Param == modelParam
	}
	return wire.NamesModel(e.Message, model)
}

func tooLong(code, message string) bool {
	return code == stringAboveMaxLength || strings.Contains(message, stringTooLong)
}

func (s *assembled) response(requestID string, body []byte) (domain.Response, error) {
	msg := domain.Message{Role: domain.RoleAssistant}
	var refusal strings.Builder
	hasCalls := false
	var web []domain.WebCall
	for _, raw := range s.result.Output {
		var item outputItem
		if err := json.Unmarshal(raw, &item); err != nil {
			return domain.Response{}, fmt.Errorf("decoding a response item: %w", err)
		}
		provider := domain.ProviderData{Provider: Name, Raw: raw}
		switch item.Type {
		case reasoningItem:
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockOpaque, Provider: provider})
		case webSearchItem:
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockOpaque, Provider: provider})
			if call, ok := webCall(item); ok {
				web = append(web, call)
			}
		case messageItem:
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
	usage := s.usage(body)
	for _, call := range web {
		usage.CostMicroUSD += call.CostMicroUSD
	}
	return domain.Response{Message: msg, Stop: stop, Usage: usage, ID: s.clean(s.result.ID), RequestID: requestID, Model: s.model, Web: web}, nil
}

func webCall(item outputItem) (domain.WebCall, bool) {
	if item.Action.Type != "search" {
		return domain.WebCall{}, false
	}
	call := domain.WebCall{ID: item.ID, Kind: domain.WebSearch, Target: item.Action.Query}
	if item.Status != "completed" {
		call.Error = item.Status
		return call, true
	}
	call.CostMicroUSD = webSearchMicroUSD
	return call, true
}

func (s *assembled) usage(body []byte) domain.Usage {
	if s.result == nil || s.result.Usage == nil {
		return priced(s.model, s.estimatedUsage(body))
	}
	return s.result.Usage.priced(s.model)
}

func (u *apiUsage) priced(model string) domain.Usage {
	input := max(u.InputTokens, 0)
	cached := min(max(u.InputTokensDetails.CachedTokens, 0), input)
	written := min(max(u.InputTokensDetails.CacheWriteTokens, 0), input-cached)
	usage := domain.Usage{InputTokens: input - cached - written, CacheReadTokens: cached, CacheWrite5mTokens: written, OutputTokens: u.OutputTokens, ReasoningTokens: min(max(u.OutputTokensDetails.ReasoningTokens, 0), max(u.OutputTokens, 0))}
	return priced(model, usage)
}

func (s *assembled) estimatedUsage(body []byte) domain.Usage {
	return domain.Usage{InputTokens: int64(len(body)+3) / 4, OutputTokens: (s.deltaBytes + 3) / 4, Estimated: true}
}

func interrupted(ctx, reqCtx context.Context, idle bool, cause error) *domain.ProviderError {
	pe := &domain.ProviderError{Kind: domain.ErrorTransport, Message: wire.ConnectionFailure(cause)}
	switch {
	case idle:
		pe.Message = wire.Silence{For: idleTimeout}.Problem(cause)
	case ctx.Err() != nil:
		pe.Kind, pe.Message = domain.ErrorCancelled, "the request was cancelled"
	case errors.Is(context.Cause(reqCtx), errRequestTimeout):
		pe.Kind, pe.Message = domain.ErrorTimeout, fmt.Sprintf("the request ran for more than %s", requestTimeout)
	}
	return pe
}

type apiKey interface {
	Reveal() string
	Redact(text string) string
	String() string
}

func (a *Adapter) keysBeside(key apiKey) wire.KeyHider {
	return wire.NewKeyHider(func(text string) string { return a.hideKeys(key.Redact(text)) }, key.String())
}

func (a *Adapter) statusError(res *http.Response, model, requestID string, hidden wire.KeyHider) attemptResult {
	raw, readErr := wire.ReadBody(res.Body, maxErrorBytes)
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
		message += wire.ForeignBodyNote(raw, hidden, a.sanitizer.Sanitize)
	}
	pe := &domain.ProviderError{Status: status, RequestID: requestID, Message: message, CustomEndpoint: a.custom}
	retry := false
	switch {
	case status < 400:
		pe.Kind, pe.Message = domain.ErrorMalformedStream, wire.UnexpectedStatus(res, hidden, a.sanitizer.Sanitize)
	case status == http.StatusUnauthorized:
		pe.Kind, pe.Message = domain.ErrorAuthentication, "the API refused the API key"
	case (status == http.StatusBadRequest || cannotPay(status, body.Error)) && wire.SaysCreditTooLow(body.Error.Message):
		pe.Kind, pe.Message = domain.ErrorBilling, wire.CreditTooLow
	case cannotPay(status, body.Error):
		pe.Kind, pe.Message = domain.ErrorBilling, wire.BillingProblem(message)
	case missingModel(status, body.Error, model):
		pe.Kind = domain.ErrorModelUnavailable
	case status == http.StatusForbidden:
		pe.Kind = domain.ErrorPermission
	case status == http.StatusNotFound:
		pe.Kind = domain.ErrorNotFound
	case status == http.StatusRequestEntityTooLarge:
		pe.Kind = domain.ErrorTooLarge
	case body.Error.Code == contextLengthExceeded:
		pe.Kind = domain.ErrorContextOverflow
	case status == http.StatusBadRequest && tooLong(body.Error.Code, body.Error.Message):
		pe.Kind = domain.ErrorTooLarge
	case status == http.StatusTooManyRequests:
		pe.Kind, retry = domain.ErrorRateLimit, true
	case status == http.StatusConflict:
		pe.Kind, retry = domain.ErrorConflict, true
	case status == http.StatusRequestTimeout || status >= 500:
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
	return attemptResult{err: pe, retry: retry, wait: wire.RetryAfter(res.Header)}
}
