package responses

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	toolImagesLead = "Images from the tool results above:"
	toolImageLabel = "From tool call %s:"
	unseenImage    = "image, left out because this model doesn't take images"
	toolErrorLead  = "The tool reported an error:\n"
)

type inputMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type contentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitzero"`
	ImageURL string `json:"image_url,omitzero"`
	Detail   string `json:"detail,omitzero"`

	PromptCacheBreakpoint *cacheBreakpoint `json:"prompt_cache_breakpoint,omitzero"`
}

type cacheBreakpoint struct {
	Mode string `json:"mode"`
}

type functionCall struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Namespace string `json:"namespace,omitzero"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type functionOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output string `json:"output"`
}

type apiTool struct {
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitzero"`
	Parameters  jsontext.Value `json:"parameters"`
	Strict      bool           `json:"strict"`
}

type toolNamespace struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Tools       []any  `json:"tools"`
}

type reasoning struct {
	Effort string `json:"effort"`
}

type apiRequest struct {
	Model           string     `json:"model"`
	Instructions    string     `json:"instructions,omitzero"`
	Input           []any      `json:"input"`
	Tools           []any      `json:"tools,omitzero"`
	ToolChoice      any        `json:"tool_choice,omitzero"`
	MaxOutputTokens int        `json:"max_output_tokens,omitzero"`
	Reasoning       *reasoning `json:"reasoning,omitzero"`
	Include         []string   `json:"include,omitzero"`
	Store           bool       `json:"store"`
	Stream          bool       `json:"stream"`

	cacheFields
}

type cacheFields struct {
	PromptCacheKey string        `json:"prompt_cache_key,omitzero"`
	CacheControl   *cacheControl `json:"cache_control,omitzero"`
}

type cacheControl struct {
	Type string `json:"type"`
}

type functionName struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type allowedTools struct {
	Type  string         `json:"type"`
	Mode  string         `json:"mode"`
	Tools []functionName `json:"tools"`
}

type configurationUpdate struct {
	Type      string    `json:"type"`
	Reasoning reasoning `json:"reasoning"`
}

const (
	webSearchName        = "web_search"
	conversationKeyBytes = 16
)

func (a *Adapter) WebTools() []string {
	if a.service.searchTool == "" {
		return nil
	}
	return []string{webSearchName}
}

type webSearchTool struct {
	Type string `json:"type"`
}

func (s *Service) buildBody(req domain.Request, opts bodyOptions) ([]byte, error) {
	if req.Model == "" {
		return nil, errors.New("no model given")
	}
	if req.MaxOutputTokens <= 0 {
		return nil, errors.New("the output token limit must be positive")
	}
	return opts.format.body(s, req, opts)
}

func (o bodyOptions) levelNow(req domain.Request) (string, error) {
	effort := o.effort
	switch {
	case req.Effort == (domain.Effort{}):
	case o.features[featureEffort]:
		effort = domain.NamedEffort(req.Effort.Top, "")
	default:
		effort = domain.NamedEffort(domain.EffortNow(req.Messages, req.Effort.Start), "")
	}
	if problem := domain.EffortProblem(req.Model, effort, o.facts.efforts); problem != "" {
		return "", errors.New(problem)
	}
	return effort, nil
}

func schemaOf(spec domain.ToolSpec) (jsontext.Value, error) {
	schema := jsontext.Value(spec.InputSchema)
	if !schema.IsValid() || schema.Kind() != '{' {
		return nil, fmt.Errorf("tool %q: the input schema is not a JSON object", spec.Name)
	}
	return schema, nil
}

func (f responsesFormat) body(s *Service, req domain.Request, opts bodyOptions) ([]byte, error) {
	effort, err := opts.levelNow(req)
	if err != nil {
		return nil, err
	}
	if opts.features[featureEffort] && req.Effort != (domain.Effort{}) {
		opts.effortChanges = domain.EffortChanges(req.Messages, defaultEffort)
	}
	system := req.System
	if s.systemInstructions {
		system = ""
	}
	input, err := s.convert(req.Model, system, req.Messages, opts)
	if err != nil {
		return nil, err
	}
	body := apiRequest{
		Model:           req.Model,
		Input:           input,
		Include:         []string{"reasoning.encrypted_content"},
		Stream:          true,
		MaxOutputTokens: s.outputLimit(opts.facts, req.MaxOutputTokens),
	}
	if s.systemInstructions {
		body.Instructions = req.System
	}
	if s.cacheFields != nil {
		body.cacheFields = s.cacheFields(req.Model, conversationKey(req.Trace))
	}
	if s.ownServer {
		body.cacheFields = body.usable(opts.features)
		if !opts.features[featureInclude] {
			body.Include = nil
		}
	}
	if effort != "" && (!s.ownServer || opts.features[featureReasoning]) {
		body.Reasoning = &reasoning{Effort: effort}
	}
	noToolUse := req.NoToolUse || opts.summarize
	if tools := req.ToolsNow(); len(tools) > 0 && (!noToolUse || !s.noToolChoice) {
		body.Tools = make([]any, 0, len(tools)+1)
		for _, spec := range tools {
			schema, err := schemaOf(spec)
			if err != nil {
				return nil, err
			}
			body.Tools = append(body.Tools, apiTool{Type: "function", Name: spec.Name, Description: spec.Description, Parameters: schema})
		}
		if s.namespace != "" {
			body.Tools = []any{toolNamespace{Type: "namespace", Name: s.namespace, Description: "Zest's tools", Tools: body.Tools}}
		}
		restricts := opts.features[featureAllowedTools]
		if s.searchTool != "" && !opts.noSearch && (req.WebNow() || (restricts && req.WebAtStart())) {
			body.Tools = append(body.Tools, webSearchTool{Type: s.searchTool})
		}
		switch {
		case noToolUse:
			body.ToolChoice = "none"
		case restricts && req.WebAtStart() && !req.WebNow():
			body.ToolChoice = withoutWeb(tools)
		}
	}
	return json.Marshal(body)
}

func (c cacheFields) usable(features map[string]bool) cacheFields {
	if !features[featureCacheKey] {
		c.PromptCacheKey = ""
	}
	if !features[featureCacheMark] {
		c.CacheControl = nil
	}
	return c
}

func conversationKey(trace domain.TraceScope) string {
	if trace.SessionID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trace.SessionID + " " + trace.ParentCallID))
	return hex.EncodeToString(sum[:conversationKeyBytes])
}

func withoutWeb(tools []domain.ToolSpec) allowedTools {
	allowed := allowedTools{Type: featureAllowedTools, Mode: "auto"}
	for _, spec := range tools {
		allowed.Tools = append(allowed.Tools, functionName{Type: "function", Name: spec.Name})
	}
	return allowed
}

func systemContent(system string, opts bodyOptions) any {
	if !opts.features[featureBreakpoint] {
		return system
	}
	return []contentPart{{Type: "input_text", Text: system, PromptCacheBreakpoint: &cacheBreakpoint{Mode: "explicit"}}}
}

func (responsesFormat) added(s *Service, model string, messages []domain.Message, opts bodyOptions) (any, error) {
	return s.convert(model, "", messages, opts)
}

func (s *Service) convert(model, system string, messages []domain.Message, opts bodyOptions) ([]any, error) {
	start, summary := wire.LastSummary(messages, s.Name)
	messages = messages[start:]
	out := make([]any, 0, len(messages)+2+len(opts.extra))
	if system != "" {
		out = append(out, inputMessage{Role: "developer", Content: systemContent(system, opts)})
	}
	if summary != "" {
		out = append(out, inputMessage{Role: roleUser, Content: summary})
	}
	for i, m := range messages {
		switch m.Role {
		case domain.RoleUser:
			converted, err := userMessages(m, opts.facts)
			if err != nil {
				return nil, err
			}
			if level, ok := opts.effortChanges[start+i]; ok {
				converted = slices.Insert(converted, len(converted)-1, any(configurationUpdate{Type: featureEffort, Reasoning: reasoning{Effort: level}}))
			}
			out = append(out, converted...)
		case domain.RoleAssistant:
			out = s.appendAssistant(out, model, m)
		default:
			return nil, fmt.Errorf("a message has an unknown role %d", m.Role)
		}
	}
	for _, text := range opts.extra {
		out = append(out, inputMessage{Role: roleUser, Content: text})
	}
	return out, nil
}

func userMessages(m domain.Message, facts Model) ([]any, error) {
	var out []any
	var parts []contentPart
	var toolImages []contentPart
	for _, b := range m.Blocks {
		switch b.Kind {
		case domain.BlockText:
			parts = append(parts, contentPart{Type: "input_text", Text: b.Text})
		case domain.BlockImage:
			if !facts.vision {
				parts = append(parts, contentPart{Type: "input_text", Text: "An " + unseenImage})
				continue
			}
			part, err := imagePart(b.Image, facts.noGIF)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)
		case domain.BlockToolResult:
			out = append(out, functionOutput{Type: "function_call_output", CallID: b.ToolResult.CallID, Output: resultText(b.ToolResult)})
			for _, img := range b.ToolResult.Images {
				label := contentPart{Type: "input_text", Text: fmt.Sprintf(toolImageLabel, b.ToolResult.CallID)}
				if !facts.vision {
					label.Text += " an " + unseenImage
					toolImages = append(toolImages, label)
					continue
				}
				part, err := imagePart(img, facts.noGIF)
				if err != nil {
					return nil, err
				}
				toolImages = append(toolImages, label, part)
			}
		case domain.BlockOpaque:
		default:
			return nil, fmt.Errorf("a user message has a block of unknown kind %d", b.Kind)
		}
	}
	if len(toolImages) > 0 {
		out = append(out, inputMessage{Role: roleUser, Content: append([]contentPart{{Type: "input_text", Text: toolImagesLead}}, toolImages...)})
	}
	if len(parts) > 0 {
		out = append(out, inputMessage{Role: roleUser, Content: userContent(parts)})
	}
	return out, nil
}

func resultText(result domain.ToolResult) string {
	if result.IsError {
		return toolErrorLead + result.Content
	}
	return result.Content
}

func userContent(parts []contentPart) any {
	if len(parts) == 1 && parts[0].Type == "input_text" {
		return parts[0].Text
	}
	return parts
}

func imagePart(img domain.Image, noGIF bool) (contentPart, error) {
	url, err := imageURL(img, noGIF)
	if err != nil {
		return contentPart{}, err
	}
	return contentPart{Type: "input_image", Detail: "auto", ImageURL: url}, nil
}

func imageURL(img domain.Image, noGIF bool) (string, error) {
	if noGIF {
		still, err := wire.WithoutGIF(img)
		if err != nil {
			return "", err
		}
		img = still
	}
	return "data:" + img.MediaType + ";base64," + base64.StdEncoding.EncodeToString(img.Data), nil
}

func saysNothing(b domain.Block) bool {
	if b.Kind != domain.BlockOpaque {
		return b.Kind == domain.BlockText && strings.TrimSpace(b.Text) == ""
	}
	var item outputItem
	return json.Unmarshal(b.Provider.Raw, &item) == nil && (item.Type == reasoningItem || item.Type == messageItem)
}

func (s *Service) appendAssistant(out []any, model string, m domain.Message) []any {
	blocks := m.Blocks
	for len(blocks) > 0 && saysNothing(blocks[len(blocks)-1]) {
		blocks = blocks[:len(blocks)-1]
	}
	for _, b := range blocks {
		unread := s.ownServer && b.Kind == domain.BlockToolCall && !wire.ReadableInput(b.ToolCall.Input)
		if !unread && b.Provider.Provider == s.blockOrigin() && b.Provider.Model == model && len(b.Provider.Raw) > 0 {
			out = append(out, jsontext.Value(b.Provider.Raw))
			continue
		}
		switch b.Kind {
		case domain.BlockText:
			out = append(out, inputMessage{Role: roleAssistant, Content: b.Text})
		case domain.BlockToolCall:
			out = append(out, functionCall{Type: "function_call", CallID: b.ToolCall.ID, Namespace: s.namespace, Name: b.ToolCall.Name, Arguments: string(wire.CallInput(b.ToolCall.Input))})
		}
	}
	return out
}
