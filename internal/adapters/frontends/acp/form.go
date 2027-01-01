package acp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

type formParams struct {
	SessionID  string     `json:"sessionId"`
	ToolCallID string     `json:"toolCallId"`
	Mode       string     `json:"mode"`
	Message    string     `json:"message"`
	Schema     formSchema `json:"requestedSchema"`
}

type formSchema struct {
	Type       string     `json:"type"`
	Properties formFields `json:"properties"`
}

type formFields struct {
	Choice formField `json:"choice"`
	Own    formField `json:"own_answer"`
}

type formField struct {
	Type        string       `json:"type"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitzero"`
	OneOf       []formOption `json:"oneOf,omitzero"`
}

type formOption struct {
	Const       string `json:"const"`
	Title       string `json:"title"`
	Description string `json:"description,omitzero"`
}

type formResult struct {
	Action  string `json:"action"`
	Content struct {
		Choice jsontext.Value `json:"choice"`
		Own    jsontext.Value `json:"own_answer"`
	} `json:"content"`
}

func (s *sess) askInForm(ctx context.Context, q agentdomain.UserQuestion) (string, error) {
	reveal := s.a.cfg.Sanitizer.Reveal
	options := make([]formOption, 0, len(q.Choices))
	for i, c := range q.Choices {
		options = append(options, formOption{Const: choiceOptionPrefix + strconv.Itoa(i+1), Title: reveal(c.Text), Description: reveal(c.Detail)})
	}
	params := formParams{
		SessionID:  s.id,
		ToolCallID: q.CallID,
		Mode:       "form",
		Message:    "Question from " + q.From() + ": " + reveal(q.Question) + "\n\n" + q.AllowsNothing(),
		Schema: formSchema{Type: "object", Properties: formFields{
			Choice: formField{Type: "string", Title: "Choices", OneOf: options},
			Own:    formField{Type: "string", Title: "An answer of your own", Description: "Counts instead of a choice."},
		}},
	}
	s.endMessage()
	s.setState(stateBlocked)
	raw, err := s.a.conn.call(ctx, methodElicit, params)
	if ctx.Err() != nil {
		return "", fmt.Errorf("%w: %w", agentdomain.ErrQuestionCancelled, ctx.Err())
	}
	s.setState(stateRunning)
	if editorErr, answered := errors.AsType[*editorError](err); answered {
		s.notice("warning", fmt.Sprintf("the editor answered the model's question with %v, so the model is told that nobody can answer", editorErr))
		return "", fmt.Errorf("%w: %w", agentdomain.ErrNoUser, err)
	}
	if err != nil {
		return "", fmt.Errorf("%w: the editor gave no answer: %w", agentdomain.ErrQuestionCancelled, err)
	}
	return formAnswer(raw, q)
}

func formAnswer(raw jsontext.Value, q agentdomain.UserQuestion) (string, error) {
	var r formResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", fmt.Errorf("%w: the editor's answer can't be read: %w", agentdomain.ErrQuestionCancelled, err)
	}
	if r.Action != "accept" {
		return "", agentdomain.ErrQuestionCancelled
	}
	if own, ok := q.OwnAnswer(formText(r.Content.Own)); ok {
		return own, nil
	}
	chosen := formText(r.Content.Choice)
	for i, c := range q.Choices {
		if chosen == choiceOptionPrefix+strconv.Itoa(i+1) {
			return c.Text, nil
		}
	}
	return "", fmt.Errorf("%w: the editor sent no choice the question offered", agentdomain.ErrQuestionCancelled)
}

func formText(value jsontext.Value) string {
	var text string
	if value.Kind() != '"' || json.Unmarshal(value, &text) != nil {
		return ""
	}
	return text
}
