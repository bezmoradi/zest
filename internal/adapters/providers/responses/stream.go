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
	webSearchItem = "web_search_call"
	messageItem   = "message"
	reasoningItem = "reasoning"

	namelessCall = "a tool call came without its call ID or name"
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
	ID                string            `json:"id"`
	Model             string            `json:"model"`
	Output            []jsontext.Value  `json:"output"`
	Error             *apiError         `json:"error"`
	ErrorType         looseText         `json:"error_type"`
	Usage             listed[*apiUsage] `json:"usage"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
}

type outputItem struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Status string `json:"status"`
	Action struct {
		Type    string   `json:"type"`
		Query   string   `json:"query"`
		Queries []string `json:"queries"`
		URL     string   `json:"url"`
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
	InputTokens         count                 `json:"input_tokens"`
	OutputTokens        count                 `json:"output_tokens"`
	InputTokensDetails  listed[inputDetails]  `json:"input_tokens_details"`
	OutputTokensDetails listed[outputDetails] `json:"output_tokens_details"`

	toldCost
}

type inputDetails struct {
	CachedTokens     count `json:"cached_tokens"`
	CacheWriteTokens count `json:"cache_write_tokens"`
}

type outputDetails struct {
	ReasoningTokens count `json:"reasoning_tokens"`
}

type toldCost struct {
	CostTicks   toldUSD      `json:"cost_in_usd_ticks"`
	Cost        toldUSD      `json:"cost"`
	IsBYOK      listed[bool] `json:"is_byok"`
	CostDetails listed[struct {
		UpstreamInferenceCost toldUSD `json:"upstream_inference_cost"`
	}] `json:"cost_details"`
}

type reading struct {
	service    *Service
	facts      func(answered, asked string) Model
	asked      string
	model      string
	asksFor    int
	prompt     domain.Usage
	clean      func(id string) string
	counted    *apiUsage
	deltaBytes int64
	forwarded  bool
	events     int
	known      bool
	ended      bool
}

type responsesAnswer struct {
	*reading
	terminal string
	result   *apiResponse
	webSent  map[string]bool
}

func (r *reading) forward(text string, onText domain.OnText) {
	r.deltaBytes += int64(len(text))
	if onText != nil && text != "" {
		r.forwarded = true
		onText(domain.TextDelta{Text: text})
	}
}

func (s *responsesAnswer) complete() bool { return s.terminal != "" }

func (s *responsesAnswer) answered() bool { return s.complete() }

func (*responsesAnswer) awaited() string { return "its response.completed event" }

type attemptResult struct {
	resp  domain.Response
	err   *domain.ProviderError
	retry bool
	wait  time.Duration
}

func (a *Adapter) attempt(ctx, reqCtx context.Context, req domain.Request, as format, body []byte, prompt domain.Usage, key wire.Key, onText domain.OnText, t *wire.Timing) attemptResult {
	attemptCtx, cancelAttempt := context.WithCancelCause(reqCtx)
	defer cancelAttempt(nil)
	silence := wire.WatchSilence(a.tuning.Load().SilenceTimeout, cancelAttempt)
	defer silence.Stop()
	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, a.base+as.path(), bytes.NewReader(body))
	if err != nil {
		return attemptResult{err: &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "creating the HTTP request: " + err.Error()}}
	}
	if key.Reveal() != "" {
		httpReq.Header.Set("authorization", "Bearer "+key.Reveal())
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
	requestID := hidden.ServerID(res.Header.Get("x-request-id"))
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			a.logger.Warn(ctx, "closing the API response failed", "request_id", requestID, "error", cerr.Error())
		}
	}()
	if res.StatusCode != http.StatusOK {
		return a.statusError(res, req.Model, requestID, hidden)
	}
	asm := &reading{service: a.service, facts: a.factsOf, asked: req.Model, model: req.Model, asksFor: req.MaxOutputTokens, prompt: prompt, clean: hidden.ServerID}
	reader := as.reader(asm)
	fail := func(pe *domain.ProviderError) attemptResult {
		pe.RequestID = requestID
		pe.ForeignStream = asm.ended && !asm.known
		a.tuning.Load().MarkBroken(pe)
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
	scanner.Buffer(make([]byte, 64<<10), wire.MaxLineBytes)
	sawDone := false
	for !reader.complete() && scanner.Scan() {
		if capped.Exhausted() {
			return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: wire.ErrReplyTooLarge.Error()})
		}
		data, isData := bytes.CutPrefix(scanner.Bytes(), []byte(wire.DataPrefix))
		if !isData {
			continue
		}
		data = bytes.TrimSpace(data)
		if t.FirstEvent == 0 {
			t.FirstEvent = time.Since(t.Start)
		}
		if string(data) == wire.DoneMarker {
			sawDone = true
			break
		}
		asm.events++
		if pe := reader.add(data, onText); pe != nil {
			return fail(pe)
		}
	}
	asm.ended = scanner.Err() == nil
	switch err := scanner.Err(); {
	case errors.Is(err, bufio.ErrTooLong):
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: wire.ErrEventTooLarge.Error()})
	case errors.Is(err, wire.ErrReplyTooLarge):
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error()})
	case err != nil:
		return fail(wire.Interrupted(ctx, reqCtx, silence, err))
	case !reader.answered() && asm.events > 0 && !asm.known:
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "the stream ended without one event of a response"})
	case !reader.answered() && sawDone:
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "the stream ended with " + wire.DoneMarker + " before " + reader.awaited()})
	case !reader.answered():
		return fail(&domain.ProviderError{Kind: domain.ErrorTransport, Message: "the connection closed before the response was complete"})
	}
	resp, err := reader.response(requestID, onText)
	if err != nil {
		return fail(&domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: err.Error()})
	}
	if detail := hidden.Hide(resp.Stop.Detail); detail != resp.Stop.Detail {
		resp.Stop.Detail = detail
		resp.Message.Blocks = withHiddenRefusal(resp.Message.Blocks, detail)
	}
	resp.Stop.Raw = hidden.ServerID(resp.Stop.Raw)
	return attemptResult{resp: resp}
}

func argumentsOf(written string) []byte {
	if strings.TrimSpace(written) == "" {
		return []byte("{}")
	}
	return []byte(written)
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

func (s *responsesAnswer) forwardWeb(call domain.WebCall, onText domain.OnText) {
	if onText == nil || s.webSent[call.ID] {
		return
	}
	if s.webSent == nil {
		s.webSent = map[string]bool{}
	}
	s.webSent[call.ID] = true
	onText(domain.TextDelta{Web: call})
}

func (s *responsesAnswer) add(data []byte, onText domain.OnText) *domain.ProviderError {
	var event streamEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "a stream event can't be read: " + wire.JSONProblem(err)}
	}
	s.known = s.known || event.Type == "error" || strings.HasPrefix(event.Type, "response.")
	if event.Response != nil && event.Response.Model != "" {
		s.model = s.clean(event.Response.Model)
	}
	switch event.Type {
	case "response.output_item.added":
		if onText != nil {
			onText(domain.TextDelta{Begun: true})
		}
	case "response.output_text.delta":
		s.forward(event.Delta, onText)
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
		s.terminal, s.result, s.counted = event.Type, event.Response, event.Response.Usage.value
		if event.Type == "response.failed" {
			if e := s.result.Error; e != nil {
				e.Type = cmp.Or(s.result.ErrorType, e.Type)
				return s.service.streamFailure(*e)
			}
			return s.service.streamFailure(apiError{Message: "the response failed"})
		}
	case "error":
		var nested struct {
			Error *apiError `json:"error"`
		}
		if err := json.Unmarshal(data, &nested); err != nil {
			return &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "an error event can't be read: " + wire.JSONProblem(err)}
		}
		if nested.Error != nil {
			return s.service.streamFailure(*nested.Error)
		}
		return s.service.streamFailure(apiError{Code: event.Code, Message: event.Message})
	}
	return nil
}

func (s *responsesAnswer) response(requestID string, onText domain.OnText) (domain.Response, error) {
	if s.terminal == "response.completed" && s.cutAtLimit() {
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
				return domain.Response{}, errors.New(namelessCall)
			}
			hasCalls = true
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockToolCall, Provider: provider, ToolCall: domain.ToolCall{
				ID: item.CallID, Name: item.Name, Input: argumentsOf(item.Arguments),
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
	for _, call := range web {
		s.forwardWeb(call, onText)
	}
	return domain.Response{Message: msg, Stop: stop, Usage: usage, ID: s.clean(s.result.ID), RequestID: requestID, Model: s.model, Web: web}, nil
}

func (s *reading) cutAtLimit() bool {
	if !s.service.countsCuts || s.counted == nil {
		return false
	}
	return int64(s.counted.OutputTokens) >= int64(s.facts(s.asked, s.asked).longestAnswer(s.asksFor))
}

func (s *responsesAnswer) webCall(item outputItem) (domain.WebCall, bool) {
	if item.Type != webSearchItem && item.Type != s.service.searchTool {
		return domain.WebCall{}, false
	}
	call := domain.WebCall{ID: item.ID}
	switch item.Action.Type {
	case "search":
		call.Kind, call.Target = domain.WebSearch, cmp.Or(item.Action.Query, strings.Join(item.Action.Queries, "; "))
	case "open_page":
		call.Kind, call.Target = domain.WebFetch, item.Action.URL
	default:
		return domain.WebCall{}, false
	}
	switch {
	case item.Status != "completed":
		call.Error = item.Status
	case call.Kind == domain.WebSearch:
		call.CostMicroUSD = s.facts(s.model, s.asked).pricing.searchMicroUSD
	}
	return call, true
}

func (s *reading) usage() domain.Usage {
	usage, _ := s.cost()
	return usage
}

func (s *reading) cost() (usage domain.Usage, reported bool) {
	pricing := s.facts(s.model, s.asked).pricing
	if s.counted == nil {
		return pricing.of(s.model, s.estimatedUsage()), false
	}
	counted := s.counted.usage()
	if s.service.reported != nil {
		if usd, ok := s.service.reported(s.counted); ok && domain.BelievableAnswerCost(usd) {
			counted.CostMicroUSD = wholeMicroUSD(math.Round(usd * microUSDPerUSD))
			return counted, true
		}
	}
	return pricing.of(s.model, counted), false
}

func (u *apiUsage) usage() domain.Usage {
	input, output, details := max(int64(u.InputTokens), 0), int64(u.OutputTokens), u.InputTokensDetails.value
	cached := min(max(int64(details.CachedTokens), 0), input)
	written := min(max(int64(details.CacheWriteTokens), 0), input-cached)
	return domain.Usage{InputTokens: input - cached - written, CacheReadTokens: cached, CacheWrite5mTokens: written, OutputTokens: output, ReasoningTokens: min(max(int64(u.OutputTokensDetails.value.ReasoningTokens), 0), max(output, 0))}
}

func (s *reading) estimatedUsage() domain.Usage {
	u := s.prompt
	u.OutputTokens = wire.TokensIn(s.deltaBytes)
	return u
}
