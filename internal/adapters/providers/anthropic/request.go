package anthropic

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type cacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitzero"`
}

var (
	cacheFiveMinutes = cacheControl{Type: "ephemeral"}
	cacheOneHour     = cacheControl{Type: "ephemeral", TTL: "1h"}
)

type systemBlock struct {
	Type         string       `json:"type"`
	Text         string       `json:"text"`
	CacheControl cacheControl `json:"cache_control"`
}

type apiTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitzero"`
	InputSchema jsontext.Value `json:"input_schema"`
}

type blockBinding struct {
	PrefixMismatchBehavior string `json:"prefix_mismatch_behavior"`
}

type thinkingConfig struct {
	Type         string       `json:"type"`
	BlockBinding blockBinding `json:"block_binding,omitzero"`
}

type outputConfig struct {
	Effort string `json:"effort"`
}

type apiMessage struct {
	Role         string           `json:"role"`
	Content      []jsontext.Value `json:"content"`
	OutputConfig *outputConfig    `json:"output_config,omitzero"`
}

type compactTrigger struct {
	Type  string `json:"type"`
	Value int    `json:"value"`
}

type compactEdit struct {
	Type                 string         `json:"type"`
	Trigger              compactTrigger `json:"trigger"`
	PauseAfterCompaction bool           `json:"pause_after_compaction"`
	Instructions         string         `json:"instructions"`
}

type contextManagement struct {
	Edits []compactEdit `json:"edits"`
}

type compactionParam struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
}

type apiRequest struct {
	Model             string             `json:"model"`
	MaxTokens         int                `json:"max_tokens"`
	Stream            bool               `json:"stream"`
	CacheControl      cacheControl       `json:"cache_control"`
	System            []systemBlock      `json:"system,omitzero"`
	Tools             []any              `json:"tools,omitzero"`
	Thinking          thinkingConfig     `json:"thinking"`
	OutputConfig      *outputConfig      `json:"output_config,omitzero"`
	ContextManagement *contextManagement `json:"context_management,omitzero"`
	Compaction        *compactionParam   `json:"compaction,omitzero"`
	Messages          []apiMessage       `json:"messages"`
}

type bodyOptions struct {
	toolsNow          bool
	system            cacheControl
	messages          cacheControl
	effort            string
	effortInPlace     bool
	bindsThinking     bool
	compactAt         int
	autoEdit          bool
	withoutCompaction bool
	summarize         bool
	focus             string
	without           map[string]bool
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolUseBlock struct {
	Type  string         `json:"type"`
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Input jsontext.Value `json:"input"`
}

type toolResultBlock struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
	IsError   bool   `json:"is_error,omitzero"`
}

type toolResultParts struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   []any  `json:"content"`
	IsError   bool   `json:"is_error,omitzero"`
}

type imageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      []byte `json:"data"`
}

type imageBlock struct {
	Type   string      `json:"type"`
	Source imageSource `json:"source"`
}

var wireOptions = json.JoinOptions(jsontext.PreserveRawStrings(true))

func buildBody(req domain.Request, opts bodyOptions) ([]byte, error) {
	if req.Model == "" {
		return nil, errors.New("no model given")
	}
	if req.MaxOutputTokens <= 0 {
		return nil, errors.New("the output token limit must be positive")
	}
	body := apiRequest{
		Model:        req.Model,
		MaxTokens:    req.MaxOutputTokens,
		Stream:       true,
		CacheControl: opts.messages,
		Thinking: thinkingConfig{
			Type:         "adaptive",
			BlockBinding: bindingOf(req, opts),
		},
	}
	if req.System != "" {
		body.System = []systemBlock{{Type: "text", Text: req.System, CacheControl: opts.system}}
	}
	messages := viewed(req, opts)
	effort := planEffort(req, messages, opts)
	if effort.top != "" {
		body.OutputConfig = &outputConfig{Effort: effort.top}
	}
	switch {
	case opts.summarize:
		body.Compaction = &compactionParam{Type: "summarize", Instructions: summaryInstructions(opts.focus)}
	case opts.autoEdit:
		body.ContextManagement = &contextManagement{Edits: []compactEdit{{
			Type:                 "compact_20260112",
			Trigger:              compactTrigger{Type: "input_tokens", Value: opts.compactAt},
			PauseAfterCompaction: req.PauseCompacted,
			Instructions:         summaryInstructions(""),
		}}}
	}
	plan := planTools(req, opts)
	if len(plan.tools) > 0 {
		body.Tools = make([]any, 0, len(plan.tools)+2)
	}
	for _, spec := range plan.tools {
		schema := jsontext.Value(spec.InputSchema)
		if !schema.IsValid() || schema.Kind() != '{' {
			return nil, fmt.Errorf("tool %q: the input schema is not a JSON object", spec.Name)
		}
		body.Tools = append(body.Tools, definitionOf(spec))
	}
	if plan.web && len(body.Tools) > 0 {
		body.Tools = append(body.Tools, webTools()...)
	}
	body.Messages = make([]apiMessage, 0, len(messages))
	for i, m := range messages {
		if req.DropThinking && !opts.bindsThinking {
			m = withoutThinking(m)
		}
		m = sendable(m)
		if len(m.Blocks) == 0 {
			continue
		}
		msg, err := wireMessage(m)
		if err != nil {
			return nil, fmt.Errorf("message %d: %w", i, err)
		}
		body.Messages = append(body.Messages, msg)
		if change, ok := plan.after[i]; ok {
			system, err := changeMessage(change)
			if err != nil {
				return nil, err
			}
			body.Messages = append(body.Messages, system)
		}
		if level, ok := effort.after[i]; ok {
			body.Messages = append(body.Messages, effortChange(level))
		}
	}
	if err := markPreviousEnd(body.Messages, opts.messages); err != nil {
		return nil, err
	}
	out, err := json.Marshal(body, wireOptions)
	if err != nil {
		return nil, fmt.Errorf("encoding the request: %w", err)
	}
	return out, nil
}

func viewed(req domain.Request, opts bodyOptions) []domain.Message {
	return withoutAbandonedCalls(view(req.Messages), !opts.summarize)
}

func bindingOf(req domain.Request, opts bodyOptions) blockBinding {
	switch {
	case !opts.bindsThinking:
		return blockBinding{}
	case req.DropThinking:
		return blockBinding{PrefixMismatchBehavior: "drop_block"}
	}
	return blockBinding{PrefixMismatchBehavior: "error"}
}

func withoutThinking(m domain.Message) domain.Message {
	m.Blocks = slices.DeleteFunc(slices.Clone(m.Blocks), isThinking)
	return m
}

func sendable(m domain.Message) domain.Message {
	if m.Role != domain.RoleAssistant {
		return m
	}
	kept := domain.Message{Role: m.Role}
	for _, b := range m.Blocks {
		if (b.Kind != domain.BlockText || b.Text != "") && !blankCompaction(b) {
			kept.Blocks = append(kept.Blocks, b)
		}
	}
	if !slices.ContainsFunc(kept.Blocks, saysSomething) {
		kept.Blocks = nil
	}
	return kept
}

func saysSomething(b domain.Block) bool {
	if b.Kind == domain.BlockText {
		return strings.TrimSpace(b.Text) != ""
	}
	return !isThinking(b)
}

func isThinking(b domain.Block) bool {
	if b.Kind != domain.BlockOpaque {
		return false
	}
	var head struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(b.Provider.Raw, &head) == nil && (head.Type == "thinking" || head.Type == "redacted_thinking")
}

func wireMessage(m domain.Message) (apiMessage, error) {
	var msg apiMessage
	switch m.Role {
	case domain.RoleUser:
		msg.Role = "user"
	case domain.RoleAssistant:
		msg.Role = "assistant"
	default:
		return msg, fmt.Errorf("unknown role %d", int(m.Role))
	}
	msg.Content = make([]jsontext.Value, 0, len(m.Blocks))
	for i, b := range m.Blocks {
		v, err := wireBlock(b)
		if err != nil {
			return msg, fmt.Errorf("block %d: %w", i, err)
		}
		msg.Content = append(msg.Content, v)
	}
	return msg, nil
}

func wireBlock(b domain.Block) (jsontext.Value, error) {
	if b.Provider.Provider == Name && len(b.Provider.Raw) > 0 {
		raw := jsontext.Value(b.Provider.Raw)
		if !raw.IsValid() || raw.Kind() != '{' {
			return nil, errors.New("the stored provider block is not a JSON object")
		}
		return raw, nil
	}
	var v any
	switch b.Kind {
	case domain.BlockText:
		v = textBlock{Type: "text", Text: b.Text}
	case domain.BlockToolCall:
		v = toolUseBlock{Type: "tool_use", ID: b.ToolCall.ID, Name: b.ToolCall.Name, Input: wire.CallInput(b.ToolCall.Input)}
	case domain.BlockToolResult:
		r := b.ToolResult
		if len(r.Images) == 0 {
			v = toolResultBlock{Type: "tool_result", ToolUseID: r.CallID, Content: r.Content, IsError: r.IsError}
			break
		}
		parts, err := resultParts(r)
		if err != nil {
			return nil, err
		}
		v = toolResultParts{Type: "tool_result", ToolUseID: r.CallID, Content: parts, IsError: r.IsError}
	case domain.BlockImage:
		img, err := wireImage(b.Image)
		if err != nil {
			return nil, err
		}
		v = img
	case domain.BlockOpaque:
		return nil, fmt.Errorf("an opaque block from provider %q can't be sent to %s", b.Provider.Provider, Name)
	default:
		return nil, fmt.Errorf("unknown block kind %d", int(b.Kind))
	}
	out, err := json.Marshal(v, wireOptions)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func wireImage(img domain.Image) (imageBlock, error) {
	if !domain.KnownMediaType(img.MediaType) || len(img.Data) == 0 {
		return imageBlock{}, fmt.Errorf("image %q: no data or an unknown media type %q", img.Name, img.MediaType)
	}
	return imageBlock{Type: "image", Source: imageSource{Type: "base64", MediaType: img.MediaType, Data: img.Data}}, nil
}

func resultParts(r domain.ToolResult) ([]any, error) {
	parts := make([]any, 0, len(r.Images)+1)
	parts = append(parts, textBlock{Type: "text", Text: r.Content})
	for _, image := range r.Images {
		img, err := wireImage(image)
		if err != nil {
			return nil, fmt.Errorf("tool result %q: %w", r.CallID, err)
		}
		parts = append(parts, img)
	}
	return parts, nil
}
