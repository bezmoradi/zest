package responses

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	chatPath = "/chat/completions"

	featureStreamOptions    = "stream_options"
	featureIncludeUsage     = "include_usage"
	featureReasoningEffort  = "reasoning_effort"
	featureReasoningContent = "reasoning_content"

	roleSystem    = "system"
	roleUser      = "user"
	roleAssistant = "assistant"
	roleTool      = "tool"

	betweenTexts = "\n\n"
)

type chatFormat struct{}

type chatRequest struct {
	Model           string             `json:"model"`
	Messages        []chatMessage      `json:"messages"`
	Tools           []chatTool         `json:"tools,omitzero"`
	MaxTokens       int                `json:"max_tokens"`
	Stream          bool               `json:"stream"`
	StreamOptions   *chatStreamOptions `json:"stream_options,omitzero"`
	ReasoningEffort string             `json:"reasoning_effort,omitzero"`

	cacheFields
}

type chatStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatTool struct {
	Type     string           `json:"type"`
	Function chatToolFunction `json:"function"`
}

type chatToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitzero"`
	Parameters  jsontext.Value `json:"parameters"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    any            `json:"content"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitzero"`
	ToolCallID string         `json:"tool_call_id,omitzero"`

	chatThinking
}

type chatThinking struct {
	ReasoningContent string `json:"reasoning_content,omitzero"`
	Reasoning        string `json:"reasoning,omitzero"`
}

type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatFunctionCall `json:"function"`
}

type chatFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitzero"`
	ImageURL *chatImageURL `json:"image_url,omitzero"`
}

type chatImageURL struct {
	URL string `json:"url"`
}

func (chatFormat) path() string { return chatPath }

func (chatFormat) effortField() string { return featureReasoningEffort }

func (chatFormat) optionalFields() []string {
	return []string{featureCacheKey, featureCacheMark, featureStreamOptions, featureIncludeUsage, featureReasoningEffort, featureReasoningContent, featureReasoning}
}

func (chatFormat) reader(r *reading) answerReader {
	return &chatAnswer{reading: r}
}

func (f chatFormat) body(s *Service, req domain.Request, opts bodyOptions) ([]byte, error) {
	effort, err := opts.levelNow(req)
	if err != nil {
		return nil, err
	}
	messages, err := chatMessages(s, req.Model, req.System, req.Messages, opts)
	if err != nil {
		return nil, err
	}
	body := chatRequest{Model: req.Model, Messages: messages, MaxTokens: s.outputLimit(opts.facts, req.MaxOutputTokens), Stream: true}
	if opts.features[featureStreamOptions] && opts.features[featureIncludeUsage] {
		body.StreamOptions = &chatStreamOptions{IncludeUsage: true}
	}
	if opts.features[featureReasoningEffort] {
		body.ReasoningEffort = effort
	}
	body.cacheFields = s.cacheFields(req.Model, conversationKey(req.Trace)).usable(opts.features)
	if req.NoToolUse || opts.summarize {
		return json.Marshal(body)
	}
	for _, spec := range req.ToolsNow() {
		schema, err := schemaOf(spec)
		if err != nil {
			return nil, err
		}
		body.Tools = append(body.Tools, chatTool{Type: "function", Function: chatToolFunction{Name: spec.Name, Description: spec.Description, Parameters: schema}})
	}
	return json.Marshal(body)
}

func (chatFormat) added(s *Service, model string, messages []domain.Message, opts bodyOptions) (any, error) {
	return chatMessages(s, model, "", messages, opts)
}

func chatOrigin(s *Service) string {
	return s.blockOrigin() + " over " + domain.FormatChat
}

type chatMessageList []chatMessage

func (l *chatMessageList) user(parts ...chatPart) {
	if len(parts) == 0 {
		return
	}
	if last := len(*l) - 1; last >= 0 {
		if said, isUser := (*l)[last].Content.([]chatPart); isUser {
			(*l)[last].Content = append(said, parts...)
			return
		}
	}
	*l = append(*l, chatMessage{Role: roleUser, Content: parts})
}

func (l chatMessageList) settled() []chatMessage {
	for i, m := range l {
		if parts, isUser := m.Content.([]chatPart); isUser {
			l[i].Content = plainText(parts)
		}
	}
	return l
}

func plainText(parts []chatPart) any {
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		if part.ImageURL != nil {
			return parts
		}
		texts = append(texts, part.Text)
	}
	return strings.Join(texts, betweenTexts)
}

func chatMessages(s *Service, model, system string, messages []domain.Message, opts bodyOptions) ([]chatMessage, error) {
	start, summary := wire.LastSummary(messages, s.Name)
	var out chatMessageList
	if system != "" {
		out = append(out, chatMessage{Role: roleSystem, Content: system})
	}
	if summary != "" {
		out.user(chatText(summary))
	}
	for _, m := range messages[start:] {
		switch m.Role {
		case domain.RoleUser:
			if err := out.addUser(m, opts.facts); err != nil {
				return nil, err
			}
		case domain.RoleAssistant:
			if err := out.addAssistant(chatOrigin(s), model, m, opts.features); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("a message has an unknown role %d", m.Role)
		}
	}
	for _, text := range opts.extra {
		out.user(chatText(text))
	}
	return out.settled(), nil
}

func chatText(text string) chatPart {
	return chatPart{Type: "text", Text: text}
}

func chatImage(img domain.Image, facts Model, unseen string) (chatPart, error) {
	if !facts.vision {
		return chatText(unseen), nil
	}
	url, err := imageURL(img, facts.noGIF)
	if err != nil {
		return chatPart{}, err
	}
	return chatPart{Type: "image_url", ImageURL: &chatImageURL{URL: url}}, nil
}

func (l *chatMessageList) addUser(m domain.Message, facts Model) error {
	var parts, toolImages []chatPart
	for _, b := range m.Blocks {
		switch b.Kind {
		case domain.BlockText:
			parts = append(parts, chatText(b.Text))
		case domain.BlockImage:
			part, err := chatImage(b.Image, facts, "An "+unseenImage)
			if err != nil {
				return err
			}
			parts = append(parts, part)
		case domain.BlockToolResult:
			*l = append(*l, chatMessage{Role: roleTool, ToolCallID: b.ToolResult.CallID, Content: resultText(b.ToolResult)})
			for _, img := range b.ToolResult.Images {
				label := fmt.Sprintf(toolImageLabel, b.ToolResult.CallID)
				part, err := chatImage(img, facts, "An "+unseenImage)
				if err != nil {
					return err
				}
				toolImages = append(toolImages, chatText(label), part)
			}
		case domain.BlockOpaque:
		default:
			return fmt.Errorf("a user message has a block of unknown kind %d", b.Kind)
		}
	}
	if len(toolImages) > 0 {
		l.user(append([]chatPart{chatText(toolImagesLead)}, toolImages...)...)
	}
	l.user(parts...)
	return nil
}

func (l *chatMessageList) addAssistant(origin, model string, m domain.Message, usable map[string]bool) error {
	said := chatMessage{Role: roleAssistant}
	for _, b := range m.Blocks {
		switch b.Kind {
		case domain.BlockToolCall:
			said.ToolCalls = append(said.ToolCalls, chatToolCall{ID: b.ToolCall.ID, Type: "function", Function: chatFunctionCall{Name: b.ToolCall.Name, Arguments: string(wire.CallInput(b.ToolCall.Input))}})
		case domain.BlockOpaque:
			if b.Provider.Provider != origin || b.Provider.Model != model {
				continue
			}
			if err := json.Unmarshal(b.Provider.Raw, &said.chatThinking); err != nil {
				return errors.New("the thinking of an earlier answer can't be read: " + wire.JSONProblem(err))
			}
		}
	}
	if !usable[featureReasoningContent] {
		said.ReasoningContent = ""
	}
	if !usable[featureReasoning] {
		said.Reasoning = ""
	}
	if text := m.Text(); strings.TrimSpace(text) != "" {
		said.Content = text
	}
	if said.Content != nil || len(said.ToolCalls) > 0 {
		*l = append(*l, said)
	}
	return nil
}
