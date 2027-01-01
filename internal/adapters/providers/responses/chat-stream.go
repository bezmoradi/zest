package responses

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	finishStop         = "stop"
	finishToolCalls    = "tool_calls"
	finishFunctionCall = "function_call"
	finishLength       = "length"
	finishFilter       = "content_filter"
)

type chatChunk struct {
	ID      string             `json:"id"`
	Model   string             `json:"model"`
	Choices []chatChoice       `json:"choices"`
	Usage   listed[*chatUsage] `json:"usage"`
	Error   jsontext.Value     `json:"error"`
}

type chatChoice struct {
	Index        int       `json:"index"`
	Delta        chatDelta `json:"delta"`
	FinishReason string    `json:"finish_reason"`
}

type chatDelta struct {
	Content   string          `json:"content"`
	Refusal   string          `json:"refusal"`
	ToolCalls []chatCallPiece `json:"tool_calls"`

	chatThinking
}

type chatCallPiece struct {
	Index    int              `json:"index"`
	ID       string           `json:"id"`
	Function chatFunctionCall `json:"function"`
}

type chatCall struct {
	id, name  string
	arguments strings.Builder
}

type chatUsage struct {
	Prompt            count                 `json:"prompt_tokens"`
	Completion        count                 `json:"completion_tokens"`
	PromptDetails     listed[inputDetails]  `json:"prompt_tokens_details"`
	CompletionDetails listed[outputDetails] `json:"completion_tokens_details"`

	toldCost
}

func (u *chatUsage) asCounted() *apiUsage {
	return &apiUsage{InputTokens: u.Prompt, OutputTokens: u.Completion, InputTokensDetails: u.PromptDetails, OutputTokensDetails: u.CompletionDetails, toldCost: u.toldCost}
}

type chatAnswer struct {
	*reading
	id               string
	begun            bool
	text             strings.Builder
	refusal          strings.Builder
	reasoningContent strings.Builder
	reasoning        strings.Builder
	calls            []*chatCall
	newest           map[int]*chatCall
	finish           string
	final            bool
}

func (c *chatAnswer) complete() bool { return c.final }

func (c *chatAnswer) answered() bool { return c.finish != "" }

func (*chatAnswer) awaited() string { return "a finish_reason" }

func (c *chatAnswer) add(data []byte, onText domain.OnText) *domain.ProviderError {
	var chunk chatChunk
	if err := json.Unmarshal(data, &chunk); err != nil {
		return &domain.ProviderError{Kind: domain.ErrorMalformedStream, Message: "a stream event can't be read: " + wire.JSONProblem(err)}
	}
	failed := len(chunk.Error) > 0 && chunk.Error.Kind() != 'n'
	if failed || chunk.Choices == nil && chunk.Usage.value == nil {
		failure, read := readFailure(data)
		if failed && !read {
			failure.Message = "the answer failed"
		}
		if failed || read {
			c.known = true
			return c.service.streamFailure(failure)
		}
	}
	c.known = c.known || chunk.Choices != nil
	c.id = cmp.Or(c.id, chunk.ID)
	if chunk.Model != "" {
		c.model = c.clean(chunk.Model)
	}
	for _, choice := range chunk.Choices {
		if choice.Index != 0 {
			continue
		}
		c.take(choice.Delta, onText)
		c.finish = cmp.Or(choice.FinishReason, c.finish)
	}
	if chunk.Usage.value != nil {
		c.counted, c.final = chunk.Usage.value.asCounted(), c.answered()
	}
	return nil
}

func (c *chatAnswer) take(delta chatDelta, onText domain.OnText) {
	if !c.begun && onText != nil && (delta.Content != "" || delta.chatThinking != chatThinking{} || len(delta.ToolCalls) > 0) {
		c.begun = true
		onText(domain.TextDelta{Begun: true})
	}
	c.think(delta.chatThinking)
	c.text.WriteString(delta.Content)
	c.forward(delta.Content, onText)
	c.refusal.WriteString(delta.Refusal)
	c.deltaBytes += int64(len(delta.Refusal))
	for _, piece := range delta.ToolCalls {
		c.deltaBytes += int64(len(piece.Function.Arguments))
		c.addPiece(piece)
	}
}

func (c *chatAnswer) think(more chatThinking) {
	c.deltaBytes += int64(len(cmp.Or(more.ReasoningContent, more.Reasoning)))
	if more.ReasoningContent != "" && c.reasoning.Len() == 0 {
		c.reasoningContent.WriteString(more.ReasoningContent)
		return
	}
	if c.reasoningContent.Len() == 0 {
		c.reasoning.WriteString(more.Reasoning)
	}
}

func (c *chatAnswer) addPiece(piece chatCallPiece) {
	call := c.newest[piece.Index]
	if call == nil || piece.ID != "" && call.id != "" && piece.ID != call.id {
		call = &chatCall{}
		c.calls = append(c.calls, call)
		if c.newest == nil {
			c.newest = map[int]*chatCall{}
		}
		c.newest[piece.Index] = call
	}
	call.id = cmp.Or(call.id, piece.ID)
	call.name = cmp.Or(call.name, piece.Function.Name)
	call.arguments.WriteString(piece.Function.Arguments)
}

func (c *chatAnswer) stop() domain.StopReason {
	if slices.Contains([]string{finishStop, finishToolCalls, finishFunctionCall}, c.finish) && c.cutAtLimit() {
		c.finish = finishLength
	}
	stop := domain.StopReason{Kind: domain.StopFinished, Raw: c.finish}
	switch c.finish {
	case finishStop, finishToolCalls, finishFunctionCall:
		switch {
		case len(c.calls) > 0:
			stop.Kind = domain.StopToolUse
		case c.refusal.Len() > 0:
			stop.Kind, stop.Detail = domain.StopRefused, c.refusal.String()
		}
	case finishLength:
		stop.Kind = domain.StopOutputLimit
	case finishFilter:
		stop.Kind, stop.Detail = domain.StopRefused, c.refusal.String()
	default:
		stop.Kind, stop.Detail = domain.StopUnexpected, "the response was incomplete"
	}
	return stop
}

func (c *chatAnswer) response(requestID string, _ domain.OnText) (domain.Response, error) {
	stop := c.stop()
	msg := domain.Message{Role: domain.RoleAssistant}
	if thinking := (chatThinking{ReasoningContent: c.reasoningContent.String(), Reasoning: c.reasoning.String()}); thinking != (chatThinking{}) {
		raw, err := json.Marshal(thinking)
		if err != nil {
			return domain.Response{}, fmt.Errorf("encoding the model's thinking: %w", err)
		}
		msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockOpaque, Provider: domain.ProviderData{Provider: chatOrigin(c.service), Model: c.asked, Raw: raw}})
	}
	if c.text.Len() > 0 {
		msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockText, Text: c.text.String()})
	}
	if stop.Kind == domain.StopToolUse {
		for _, call := range c.calls {
			if call.id == "" || call.name == "" {
				return domain.Response{}, errors.New(namelessCall)
			}
			msg.Blocks = append(msg.Blocks, domain.Block{Kind: domain.BlockToolCall, ToolCall: domain.ToolCall{ID: call.id, Name: call.name, Input: argumentsOf(call.arguments.String())}})
		}
	}
	return domain.Response{Message: msg, Stop: stop, Usage: c.usage(), ID: c.clean(c.id), RequestID: requestID, Model: c.model}, nil
}
