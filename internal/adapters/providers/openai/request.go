package openai

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	summaryLead      = "Summary of the conversation so far, written when it was compacted:\n\n"
	toolImagesLead   = "Images from the tool results above:"
	toolImageLabel   = "From tool call %s:"
	toolErrorLead    = "The tool reported an error:\n"
	compactionMarker = "compaction"
)

type apiMessage struct {
	Role       string        `json:"role"`
	Content    any           `json:"content,omitzero"`
	ToolCalls  []apiToolCall `json:"tool_calls,omitzero"`
	ToolCallID string        `json:"tool_call_id,omitzero"`
}

type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitzero"`
	ImageURL *imageURL `json:"image_url,omitzero"`
}

type imageURL struct {
	URL string `json:"url"`
}

type apiToolCall struct {
	ID       string      `json:"id"`
	Type     string      `json:"type"`
	Function apiFunction `json:"function"`
}

type apiFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type apiTool struct {
	Type     string     `json:"type"`
	Function apiToolDef `json:"function"`
}

type apiToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitzero"`
	Parameters  jsontext.Value `json:"parameters"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type apiRequest struct {
	Model               string        `json:"model"`
	Messages            []apiMessage  `json:"messages"`
	Tools               []apiTool     `json:"tools,omitzero"`
	ToolChoice          string        `json:"tool_choice,omitzero"`
	MaxCompletionTokens int           `json:"max_completion_tokens"`
	ReasoningEffort     string        `json:"reasoning_effort,omitzero"`
	Stream              bool          `json:"stream"`
	StreamOptions       streamOptions `json:"stream_options"`
}

type compactionData struct {
	Type    string `json:"type"`
	Summary string `json:"summary"`
}

func buildBody(req domain.Request, effort string, extra []apiMessage, noTools bool) ([]byte, error) {
	if req.Model == "" {
		return nil, errors.New("no model given")
	}
	if req.MaxOutputTokens <= 0 {
		return nil, errors.New("the output token limit must be positive")
	}
	body := apiRequest{
		Model:               req.Model,
		MaxCompletionTokens: req.MaxOutputTokens,
		ReasoningEffort:     effort,
		Stream:              true,
		StreamOptions:       streamOptions{IncludeUsage: true},
	}
	if req.System != "" {
		body.Messages = append(body.Messages, apiMessage{Role: "system", Content: req.System})
	}
	messages, err := convert(view(req.Messages))
	if err != nil {
		return nil, err
	}
	body.Messages = append(append(body.Messages, messages...), extra...)
	for _, spec := range req.Tools {
		schema := jsontext.Value(spec.InputSchema)
		if !schema.IsValid() || schema.Kind() != '{' {
			return nil, fmt.Errorf("tool %q: the input schema is not a JSON object", spec.Name)
		}
		body.Tools = append(body.Tools, apiTool{Type: "function", Function: apiToolDef{Name: spec.Name, Description: spec.Description, Parameters: schema}})
	}
	if (req.NoToolUse || noTools) && len(body.Tools) > 0 {
		body.ToolChoice = "none"
	}
	return json.Marshal(body)
}

func view(messages []domain.Message) []domain.Message {
	for i, m := range slices.Backward(messages) {
		if _, ok := summaryOf(m); ok {
			return messages[i:]
		}
	}
	return messages
}

func summaryOf(m domain.Message) (string, bool) {
	for _, b := range m.Blocks {
		if b.Kind != domain.BlockOpaque || b.Provider.Provider != Name {
			continue
		}
		var c compactionData
		if err := json.Unmarshal(b.Provider.Raw, &c); err == nil && c.Type == compactionMarker {
			return c.Summary, true
		}
	}
	return "", false
}

func convert(messages []domain.Message) ([]apiMessage, error) {
	var out []apiMessage
	for _, m := range messages {
		if summary, ok := summaryOf(m); ok {
			out = append(out, apiMessage{Role: "user", Content: summaryLead + summary})
			continue
		}
		switch m.Role {
		case domain.RoleUser:
			converted, err := userMessages(m)
			if err != nil {
				return nil, err
			}
			out = append(out, converted...)
		case domain.RoleAssistant:
			if a, ok := assistantMessage(m); ok {
				out = append(out, a)
			}
		default:
			return nil, fmt.Errorf("a message has an unknown role %d", m.Role)
		}
	}
	return out, nil
}

func userMessages(m domain.Message) ([]apiMessage, error) {
	var out []apiMessage
	var parts []contentPart
	var toolImages []contentPart
	for _, b := range m.Blocks {
		switch b.Kind {
		case domain.BlockText:
			parts = append(parts, contentPart{Type: "text", Text: b.Text})
		case domain.BlockImage:
			parts = append(parts, imagePart(b.Image))
		case domain.BlockToolResult:
			content := b.ToolResult.Content
			if b.ToolResult.IsError {
				content = toolErrorLead + content
			}
			out = append(out, apiMessage{Role: "tool", ToolCallID: b.ToolResult.CallID, Content: content})
			for _, img := range b.ToolResult.Images {
				toolImages = append(toolImages, contentPart{Type: "text", Text: fmt.Sprintf(toolImageLabel, b.ToolResult.CallID)}, imagePart(img))
			}
		case domain.BlockOpaque:
		default:
			return nil, fmt.Errorf("a user message has a block of unknown kind %d", b.Kind)
		}
	}
	if len(toolImages) > 0 {
		out = append(out, apiMessage{Role: "user", Content: append([]contentPart{{Type: "text", Text: toolImagesLead}}, toolImages...)})
	}
	if len(parts) > 0 {
		out = append(out, apiMessage{Role: "user", Content: userContent(parts)})
	}
	return out, nil
}

func userContent(parts []contentPart) any {
	if len(parts) == 1 && parts[0].Type == "text" {
		return parts[0].Text
	}
	return parts
}

func imagePart(img domain.Image) contentPart {
	return contentPart{Type: "image_url", ImageURL: &imageURL{URL: "data:" + img.MediaType + ";base64," + base64.StdEncoding.EncodeToString(img.Data)}}
}

func assistantMessage(m domain.Message) (apiMessage, bool) {
	var text []string
	var calls []apiToolCall
	for _, b := range m.Blocks {
		switch b.Kind {
		case domain.BlockText:
			text = append(text, b.Text)
		case domain.BlockToolCall:
			calls = append(calls, apiToolCall{ID: b.ToolCall.ID, Type: "function", Function: apiFunction{Name: b.ToolCall.Name, Arguments: string(b.ToolCall.Input)}})
		}
	}
	if len(text) == 0 && len(calls) == 0 {
		return apiMessage{}, false
	}
	a := apiMessage{Role: "assistant", ToolCalls: calls}
	if len(text) > 0 {
		a.Content = strings.Join(text, "")
	}
	return a, true
}
