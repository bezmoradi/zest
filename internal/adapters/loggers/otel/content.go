package otel

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"unicode/utf8"

	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	keyContentError = attribute.Key("zest.content.error")
	roleUser        = "user"
	roleAssistant   = "assistant"
	roleTool        = "tool"
)

type part map[string]any

type message struct {
	Role         string `json:"role"`
	Parts        []part `json:"parts"`
	FinishReason string `json:"finish_reason,omitempty"`
}

func requestContent(v any) []attribute.KeyValue {
	req, ok := v.(conversation.Request)
	if !ok {
		return nil
	}
	var attrs []attribute.KeyValue
	if req.System != "" {
		attrs = append(attrs, encoded(semconv.GenAISystemInstructionsKey, []part{{"type": "text", "content": req.System}}))
	}
	messages := make([]message, 0, len(req.Messages))
	for _, m := range req.Messages {
		messages = append(messages, messageOf(m, ""))
	}
	return append(attrs, encoded(semconv.GenAIInputMessagesKey, messages))
}

func responseContent(v any, stop string) []attribute.KeyValue {
	m, ok := v.(conversation.Message)
	if !ok {
		return nil
	}
	return []attribute.KeyValue{encoded(semconv.GenAIOutputMessagesKey, []message{messageOf(m, stop)})}
}

func toolContent(arguments, result any) []attribute.KeyValue {
	var attrs []attribute.KeyValue
	if s, ok := arguments.(string); ok {
		attrs = append(attrs, semconv.GenAIToolCallArgumentsKey.String(validText(s)))
	}
	if s, ok := result.(string); ok {
		attrs = append(attrs, semconv.GenAIToolCallResultKey.String(validText(s)))
	}
	return attrs
}

func messageOf(m conversation.Message, finish string) message {
	out := message{Role: roleUser, Parts: []part{}, FinishReason: finish}
	if m.Role == conversation.RoleAssistant {
		out.Role = roleAssistant
	}
	fromTools := 0
	for _, b := range m.Blocks {
		switch b.Kind {
		case conversation.BlockText:
			out.Parts = append(out.Parts, part{"type": "text", "content": b.Text})
		case conversation.BlockToolCall:
			out.Parts = append(out.Parts, part{"type": "tool_call", "id": b.ToolCall.ID, "name": b.ToolCall.Name, "arguments": arguments(b.ToolCall.Input)})
		case conversation.BlockToolResult:
			fromTools += 1 + len(b.ToolResult.Images)
			out.Parts = append(out.Parts, part{"type": "tool_call_response", "id": b.ToolResult.CallID, "response": b.ToolResult.Content})
			for _, image := range b.ToolResult.Images {
				out.Parts = append(out.Parts, imagePart(image))
			}
		case conversation.BlockImage:
			out.Parts = append(out.Parts, imagePart(b.Image))
		}
	}
	if fromTools > 0 && fromTools == len(out.Parts) {
		out.Role = roleTool
	}
	return out
}

func imagePart(image conversation.Image) part {
	return part{"type": "image", "modality": "image", "mime_type": image.MediaType}
}

func arguments(input []byte) any {
	if v := jsontext.Value(input); v.IsValid() {
		return v
	}
	return string(input)
}

func encoded(key attribute.Key, v any) attribute.KeyValue {
	data, err := json.Marshal(v, json.Deterministic(true), jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return keyContentError.String(validText(string(key) + ": " + err.Error()))
	}
	return key.String(string(data))
}

func validText(s string) string {
	return strings.ToValidUTF8(s, string(utf8.RuneError))
}
