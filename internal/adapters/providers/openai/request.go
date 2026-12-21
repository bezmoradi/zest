package openai

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	summaryLead      = "Summary of the conversation so far, written when it was compacted:\n\n"
	toolImagesLead   = "Images from the tool results above:"
	toolImageLabel   = "From tool call %s:"
	toolErrorLead    = "The tool reported an error:\n"
	compactionMarker = "compaction"
	cacheKeyBytes    = 16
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
}

type functionCall struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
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

type reasoning struct {
	Effort string `json:"effort"`
}

type apiRequest struct {
	Model           string     `json:"model"`
	Instructions    string     `json:"instructions,omitzero"`
	Input           []any      `json:"input"`
	Tools           []any      `json:"tools,omitzero"`
	ToolChoice      string     `json:"tool_choice,omitzero"`
	MaxOutputTokens int        `json:"max_output_tokens"`
	Reasoning       *reasoning `json:"reasoning,omitzero"`
	Include         []string   `json:"include"`
	Store           bool       `json:"store"`
	Stream          bool       `json:"stream"`
	PromptCacheKey  string     `json:"prompt_cache_key,omitzero"`
}

type compactionData struct {
	Type    string `json:"type"`
	Summary string `json:"summary"`
}

type webSearchTool struct {
	Type string `json:"type"`
}

func buildBody(req domain.Request, effort string, extra []inputMessage, summarize bool) ([]byte, error) {
	if req.Model == "" {
		return nil, errors.New("no model given")
	}
	if req.MaxOutputTokens <= 0 {
		return nil, errors.New("the output token limit must be positive")
	}
	input, err := convert(req.Messages, len(extra))
	if err != nil {
		return nil, err
	}
	for _, message := range extra {
		input = append(input, message)
	}
	body := apiRequest{
		Model:           req.Model,
		Instructions:    req.System,
		Input:           input,
		MaxOutputTokens: req.MaxOutputTokens,
		Include:         []string{"reasoning.encrypted_content"},
		Stream:          true,
		PromptCacheKey:  cacheKey(req.Trace),
	}
	if effort != "" {
		body.Reasoning = &reasoning{Effort: effort}
	}
	if len(req.Tools) > 0 {
		body.Tools = make([]any, 0, len(req.Tools)+1)
		for _, spec := range req.Tools {
			schema := jsontext.Value(spec.InputSchema)
			if !schema.IsValid() || schema.Kind() != '{' {
				return nil, fmt.Errorf("tool %q: the input schema is not a JSON object", spec.Name)
			}
			body.Tools = append(body.Tools, apiTool{Type: "function", Name: spec.Name, Description: spec.Description, Parameters: schema})
		}
		if req.Web {
			body.Tools = append(body.Tools, webSearchTool{Type: "web_search"})
		}
		if req.NoToolUse || summarize {
			body.ToolChoice = "none"
		}
	}
	return json.Marshal(body)
}

func cacheKey(scope domain.TraceScope) string {
	if scope.SessionID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(scope.SessionID + "\x00" + scope.ParentCallID))
	return hex.EncodeToString(sum[:cacheKeyBytes])
}

func lastSummary(messages []domain.Message) (int, string) {
	for i, m := range slices.Backward(messages) {
		if summary, ok := summaryOf(m); ok {
			return i, summary
		}
	}
	return -1, ""
}

func summaryOf(m domain.Message) (string, bool) {
	for _, b := range m.Blocks {
		if b.Kind != domain.BlockOpaque || b.Provider.Provider != Name || !bytes.Contains(b.Provider.Raw, []byte(compactionMarker)) {
			continue
		}
		var c compactionData
		if err := json.Unmarshal(b.Provider.Raw, &c); err == nil && c.Type == compactionMarker {
			return c.Summary, true
		}
	}
	return "", false
}

func convert(messages []domain.Message, extra int) ([]any, error) {
	start, summary := lastSummary(messages)
	messages = messages[start+1:]
	out := make([]any, 0, len(messages)+1+extra)
	if start >= 0 {
		out = append(out, inputMessage{Role: "user", Content: summaryLead + summary})
	}
	for _, m := range messages {
		switch m.Role {
		case domain.RoleUser:
			converted, err := userMessages(m)
			if err != nil {
				return nil, err
			}
			out = append(out, converted...)
		case domain.RoleAssistant:
			out = appendAssistant(out, m)
		default:
			return nil, fmt.Errorf("a message has an unknown role %d", m.Role)
		}
	}
	return out, nil
}

func userMessages(m domain.Message) ([]any, error) {
	var out []any
	var parts []contentPart
	var toolImages []contentPart
	for _, b := range m.Blocks {
		switch b.Kind {
		case domain.BlockText:
			parts = append(parts, contentPart{Type: "input_text", Text: b.Text})
		case domain.BlockImage:
			parts = append(parts, imagePart(b.Image))
		case domain.BlockToolResult:
			content := b.ToolResult.Content
			if b.ToolResult.IsError {
				content = toolErrorLead + content
			}
			out = append(out, functionOutput{Type: "function_call_output", CallID: b.ToolResult.CallID, Output: content})
			for _, img := range b.ToolResult.Images {
				toolImages = append(toolImages, contentPart{Type: "input_text", Text: fmt.Sprintf(toolImageLabel, b.ToolResult.CallID)}, imagePart(img))
			}
		case domain.BlockOpaque:
		default:
			return nil, fmt.Errorf("a user message has a block of unknown kind %d", b.Kind)
		}
	}
	if len(toolImages) > 0 {
		out = append(out, inputMessage{Role: "user", Content: append([]contentPart{{Type: "input_text", Text: toolImagesLead}}, toolImages...)})
	}
	if len(parts) > 0 {
		out = append(out, inputMessage{Role: "user", Content: userContent(parts)})
	}
	return out, nil
}

func userContent(parts []contentPart) any {
	if len(parts) == 1 && parts[0].Type == "input_text" {
		return parts[0].Text
	}
	return parts
}

func imagePart(img domain.Image) contentPart {
	return contentPart{Type: "input_image", Detail: "auto", ImageURL: "data:" + img.MediaType + ";base64," + base64.StdEncoding.EncodeToString(img.Data)}
}

func appendAssistant(out []any, m domain.Message) []any {
	for _, b := range m.Blocks {
		if b.Provider.Provider == Name && len(b.Provider.Raw) > 0 {
			out = append(out, jsontext.Value(b.Provider.Raw))
			continue
		}
		switch b.Kind {
		case domain.BlockText:
			out = append(out, inputMessage{Role: "assistant", Content: b.Text})
		case domain.BlockToolCall:
			out = append(out, functionCall{Type: "function_call", CallID: b.ToolCall.ID, Name: b.ToolCall.Name, Arguments: string(b.ToolCall.Input)})
		}
	}
	return out
}
