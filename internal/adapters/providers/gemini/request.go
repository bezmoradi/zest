package gemini

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	summaryLead      = "Summary of the conversation so far, written when it was compacted:\n\n"
	compactionMarker = "compaction"
	unsignedCall     = "c2tpcF90aG91Z2h0X3NpZ25hdHVyZV92YWxpZGF0b3I="

	userInputStep      = "user_input"
	modelOutputStep    = "model_output"
	thoughtStep        = "thought"
	functionCallStep   = "function_call"
	functionResultStep = "function_result"

	signatureField = "signature"
)

type textPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type imagePart struct {
	Type     string `json:"type"`
	MIMEType string `json:"mime_type"`
	Data     string `json:"data"`
}

type contentStep struct {
	Type    string `json:"type"`
	Content []any  `json:"content"`
}

type functionCall struct {
	Type      string         `json:"type"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments jsontext.Value `json:"arguments"`
	Signature string         `json:"signature"`
}

type functionResult struct {
	Type    string `json:"type"`
	CallID  string `json:"call_id"`
	Name    string `json:"name,omitzero"`
	IsError bool   `json:"is_error,omitzero"`
	Result  []any  `json:"result"`
}

type functionTool struct {
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitzero"`
	Parameters  jsontext.Value `json:"parameters"`
}

type generationConfig struct {
	ThinkingLevel     string `json:"thinking_level,omitzero"`
	ThinkingSummaries string `json:"thinking_summaries"`
	MaxOutputTokens   int    `json:"max_output_tokens"`
	ToolChoice        string `json:"tool_choice,omitzero"`
}

type apiRequest struct {
	Model             string           `json:"model"`
	SystemInstruction string           `json:"system_instruction,omitzero"`
	Input             []any            `json:"input"`
	Tools             []functionTool   `json:"tools,omitzero"`
	GenerationConfig  generationConfig `json:"generation_config"`
	Store             bool             `json:"store"`
	Stream            bool             `json:"stream"`
}

type compactionData struct {
	Type    string `json:"type"`
	Summary string `json:"summary"`
}

func textOf(text string) textPart {
	return textPart{Type: "text", Text: text}
}

func buildBody(req domain.Request, effort, summaryPrompt string) ([]byte, error) {
	if req.Model == "" {
		return nil, errors.New("no model given")
	}
	if req.MaxOutputTokens <= 0 || req.MaxOutputTokens > MaxOutputTokens {
		return nil, fmt.Errorf("the output token limit must be from 1 to %d", MaxOutputTokens)
	}
	if problem := domain.EffortProblem(req.Model, effort, EffortsOf(req.Model)); problem != "" {
		return nil, errors.New(problem)
	}
	input, err := convert(req.Messages, req.DropThinking)
	if err != nil {
		return nil, err
	}
	body := apiRequest{
		Model:             req.Model,
		SystemInstruction: req.System,
		Input:             input,
		GenerationConfig:  generationConfig{ThinkingLevel: effort, ThinkingSummaries: "none", MaxOutputTokens: req.MaxOutputTokens},
		Stream:            true,
	}
	if summaryPrompt != "" {
		body.Input = append(body.Input, contentStep{Type: userInputStep, Content: []any{textOf(summaryPrompt)}})
	}
	for _, spec := range req.Tools {
		schema := jsontext.Value(spec.InputSchema)
		if !schema.IsValid() || schema.Kind() != '{' {
			return nil, fmt.Errorf("tool %q: the input schema is not a JSON object", spec.Name)
		}
		body.Tools = append(body.Tools, functionTool{Type: "function", Name: spec.Name, Description: spec.Description, Parameters: schema})
	}
	if len(body.Tools) > 0 && (req.NoToolUse || summaryPrompt != "") {
		body.GenerationConfig.ToolChoice = "none"
	}
	return json.Marshal(body)
}

func convert(messages []domain.Message, dropThinking bool) ([]any, error) {
	start, summary := lastSummary(messages)
	messages = messages[start+1:]
	out := make([]any, 0, len(messages)+2)
	if start >= 0 {
		out = append(out, contentStep{Type: userInputStep, Content: []any{textOf(summaryLead + summary)}})
	}
	toolNames := map[string]string{}
	for _, m := range messages {
		var steps []any
		var err error
		switch m.Role {
		case domain.RoleUser:
			steps, err = userSteps(m, toolNames)
		case domain.RoleAssistant:
			steps, err = modelSteps(m, dropThinking)
			for _, call := range m.ToolCalls() {
				toolNames[call.ID] = call.Name
			}
		default:
			err = fmt.Errorf("a message has an unknown role %d", m.Role)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, steps...)
	}
	return out, nil
}

func lastSummary(messages []domain.Message) (int, string) {
	for i, m := range slices.Backward(messages) {
		for _, b := range m.Blocks {
			if b.Kind != domain.BlockOpaque || b.Provider.Provider != Name || !bytes.Contains(b.Provider.Raw, []byte(compactionMarker)) {
				continue
			}
			var c compactionData
			if err := json.Unmarshal(b.Provider.Raw, &c); err == nil && c.Type == compactionMarker {
				return i, c.Summary
			}
		}
	}
	return -1, ""
}

func userSteps(m domain.Message, toolNames map[string]string) ([]any, error) {
	var out, said []any
	for _, b := range m.Blocks {
		switch b.Kind {
		case domain.BlockText:
			said = append(said, textOf(b.Text))
		case domain.BlockImage:
			img, err := imageOf(b.Image)
			if err != nil {
				return nil, err
			}
			said = append(said, img)
		case domain.BlockToolResult:
			r := b.ToolResult
			result := functionResult{Type: functionResultStep, CallID: r.CallID, Name: toolNames[r.CallID], IsError: r.IsError, Result: []any{textOf(r.Content)}}
			for _, each := range r.Images {
				img, err := imageOf(each)
				if err != nil {
					return nil, err
				}
				result.Result = append(result.Result, img)
			}
			out = append(out, result)
		case domain.BlockOpaque:
		default:
			return nil, fmt.Errorf("a user message has a block of unknown kind %d", b.Kind)
		}
	}
	if len(said) > 0 {
		out = append(out, contentStep{Type: userInputStep, Content: said})
	}
	return out, nil
}

func modelSteps(m domain.Message, dropThinking bool) ([]any, error) {
	var out []any
	for _, b := range m.Blocks {
		own := b.Provider.Provider == Name && len(b.Provider.Raw) > 0
		switch {
		case own && !dropThinking:
			out = append(out, jsontext.Value(b.Provider.Raw))
		case own:
			step, kept, err := withoutThinking(b.Provider.Raw)
			if err != nil {
				return nil, err
			}
			if kept {
				out = append(out, step)
			}
		case b.Kind == domain.BlockText:
			out = append(out, contentStep{Type: modelOutputStep, Content: []any{textOf(b.Text)}})
		case b.Kind == domain.BlockToolCall:
			out = append(out, functionCall{Type: functionCallStep, ID: b.ToolCall.ID, Name: b.ToolCall.Name, Arguments: jsontext.Value(b.ToolCall.Input), Signature: unsignedCall})
		}
	}
	return out, nil
}

func withoutThinking(raw []byte) (jsontext.Value, bool, error) {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, false, fmt.Errorf("reading a saved step: %w", err)
	}
	switch stringField(fields, "type") {
	case thoughtStep:
		return nil, false, nil
	case functionCallStep:
		fields[signatureField] = jsontext.Value(`"` + unsignedCall + `"`)
	}
	step, err := encodeStep(fields)
	return step, err == nil, err
}

func encodeStep(fields map[string]jsontext.Value) (jsontext.Value, error) {
	return json.Marshal(fields, json.Deterministic(true))
}

func stringField(fields map[string]jsontext.Value, name string) string {
	var value string
	if json.Unmarshal(fields[name], &value) != nil {
		return ""
	}
	return value
}
