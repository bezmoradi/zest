package responses

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxLineBytes = 16 << 20
	dataPrefix   = "data:"
	doneMarker   = "[DONE]"

	webSearchItem = "web_search_call"
	messageItem   = "message"
	reasoningItem = "reasoning"
)

type streamEvent struct {
	Type     string       `json:"type"`
	Delta    string       `json:"delta"`
	Item     outputItem   `json:"item"`
	Response *apiResponse `json:"response"`
	Message  string       `json:"message"`
	Code     errorCode    `json:"code"`
}

type apiResponse struct {
	ID                string           `json:"id"`
	Model             string           `json:"model"`
	Output            []jsontext.Value `json:"output"`
	Error             *apiError        `json:"error"`
	ErrorType         string           `json:"error_type"`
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
	CostTicks   *float64 `json:"cost_in_usd_ticks"`
	Cost        *float64 `json:"cost"`
	IsBYOK      bool     `json:"is_byok"`
	CostDetails struct {
		UpstreamInferenceCost float64 `json:"upstream_inference_cost"`
	} `json:"cost_details"`
}

type assembled struct {
	service    *Service
	facts      func(answered, asked string) Model
	asked      string
	model      string
	asksFor    int
	prompt     domain.Usage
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

func (a *Adapter) attempt(ctx, reqCtx context.Context, req domain.Request, body []byte, prompt domain.Usage, key apiKey, onText domain.OnText, t *timing) attemptResult {
	attemptCtx, cancelAttempt := context.WithCancelCause(reqCtx)
	defer cancelAttempt(nil)
	silence := wire.WatchSilence(a.service.silence, cancelAttempt)
	defer silence.Stop()
	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "creating the HTTP request: " + err.Error()}}
	}
	if a.service.NeedsKey() {
		httpReq.Header.Set("authorization", "Bearer "+key.Reveal())
	}
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "text/event-stream")
	res, err := a.client.Do(httpReq)
	t.firstByte = time.Since(t.start)
	if err != nil {
		pe := interrupted(ctx, reqCtx, silence, err)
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
		return a.statusError(res, req.Model, requestID, hidden)
	}
	asm := &assembled{service: a.service, facts: a.factsOf, asked: req.Model, model: req.Model, asksFor: req.MaxOutputTokens, prompt: prompt, clean: hidden.ServerID}
	fail := func(pe *domain.ProviderError) attemptResult {
		pe.RequestID = requestID
		pe.StreamStarted = true
		if !pe.DoesNotFit() {
			pe.Usage = asm.usage()
		}
		if asm.forwarded && onText != nil {
			onText(domain.TextDelta{Discard: true, Broken: true})
		}
		return attemptResult{err: pe}
	}
	capped := wire.NewCappedReader(res.Body)
	answer := bufio.NewReader(silence.Reader(capped))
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
		return fail(interrupted(ctx, reqCtx, silence, err))
	case asm.terminal == "" && sawDone:
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "the stream ended with " + doneMarker + " before its response.completed event"})
	case asm.terminal == "":
		return fail(&domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"})
	}
	resp, err := asm.response(requestID)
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

func (s *assembled) add(data []byte, onText domain.OnText) *domain.ProviderError {
	var event streamEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "a stream event can't be read: " + wire.JSONProblem(err)}
	}
	if event.Response != nil && event.Response.Model != "" {
		s.model = s.clean(event.Response.Model)
	}
	switch event.Type {
	case "response.output_item.added":
		if onText != nil {
			onText(domain.TextDelta{Begun: true})
		}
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
		if call, ok := s.webCall(event.Item); ok {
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
				e.Type = cmp.Or(s.result.ErrorType, e.Type)
				return s.service.streamFailure(*e)
			}
			return s.service.streamFailure(apiError{Message: "the response failed"})
		}
	case "error":
		return s.service.streamFailure(apiError{Code: event.Code, Message: event.Message})
	}
	return nil
}

func (s *assembled) response(requestID string) (domain.Response, error) {
	if s.cutAtLimit() {
		s.terminal, s.result.IncompleteDetails.Reason = "response.incomplete", "max_output_tokens"
	}
	msg := domain.Message{Role: domain.RoleAssistant}
	var refusal strings.Builder
	hasCalls := false
	var web []domain.WebCall
	for _, raw := range s.result.Output {
		var item outputItem
		if err := json.Unmarshal(raw, &item); err != nil {
			return domain.Response{}, fmt.Errorf("decoding a response item: %w", err)
		}
		provider := domain.ProviderData{Provider: s.service.blockOrigin(), Model: s.asked, Raw: raw}
		switch item.Type {
		case reasoningItem:
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockOpaque, Provider: provider})
		case webSearchItem, s.service.searchTool:
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockOpaque, Provider: provider})
			if call, ok := s.webCall(item); ok {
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
	usage, searchesIncluded := s.cost()
	for i := range web {
		if searchesIncluded {
			web[i].CostMicroUSD = 0
		}
		usage.CostMicroUSD += web[i].CostMicroUSD
	}
	return domain.Response{Message: msg, Stop: stop, Usage: usage, ID: s.clean(s.result.ID), RequestID: requestID, Model: s.model, Web: web}, nil
}

func (s *assembled) cutAtLimit() bool {
	if !s.service.countsCuts || s.terminal != "response.completed" || s.result.Usage == nil {
		return false
	}
	return s.result.Usage.OutputTokens >= int64(s.facts(s.asked, s.asked).longestAnswer(s.asksFor))
}

func (s *assembled) webCall(item outputItem) (domain.WebCall, bool) {
	if (item.Type != webSearchItem && item.Type != s.service.searchTool) || item.Action.Type != "search" {
		return domain.WebCall{}, false
	}
	call := domain.WebCall{ID: item.ID, Kind: domain.WebSearch, Target: item.Action.Query}
	if item.Status != "completed" {
		call.Error = item.Status
		return call, true
	}
	call.CostMicroUSD = s.facts(s.model, s.asked).pricing.searchMicroUSD
	return call, true
}

func (s *assembled) usage() domain.Usage {
	usage, _ := s.cost()
	return usage
}

func (s *assembled) cost() (usage domain.Usage, reported bool) {
	pricing := s.facts(s.model, s.asked).pricing
	if s.result == nil || s.result.Usage == nil {
		return pricing.of(s.model, s.estimatedUsage()), false
	}
	counted := s.result.Usage.counted()
	if s.service.reported != nil {
		if usd, ok := s.service.reported(s.result.Usage); ok && amongPrices(usd, dearestAnswerUSD) {
			counted.CostMicroUSD = wholeMicroUSD(math.Round(usd * microUSDPerUSD))
			return counted, true
		}
	}
	return pricing.of(s.model, counted), false
}

func (u *apiUsage) counted() domain.Usage {
	input := max(u.InputTokens, 0)
	cached := min(max(u.InputTokensDetails.CachedTokens, 0), input)
	written := min(max(u.InputTokensDetails.CacheWriteTokens, 0), input-cached)
	return domain.Usage{InputTokens: input - cached - written, CacheReadTokens: cached, CacheWrite5mTokens: written, OutputTokens: u.OutputTokens, ReasoningTokens: min(max(u.OutputTokensDetails.ReasoningTokens, 0), max(u.OutputTokens, 0))}
}

func (s *assembled) estimatedUsage() domain.Usage {
	u := s.prompt
	u.OutputTokens = (s.deltaBytes + bytesPerToken - 1) / bytesPerToken
	return u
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

type apiKey interface {
	Reveal() string
	String() string
}

func (a *Adapter) keysBeside(key apiKey) wire.KeyHider {
	return wire.NewKeyHider(a.hideKeys, key.String())
}
