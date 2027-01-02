package askuser

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Name          = "ask_user"
	maxInputBytes = 64 << 10
	schema        = `{"type":"object","properties":{"question":{"type":"string"},"choices":{"type":"array","minItems":%d,"maxItems":%d,"items":{"type":"object","properties":{"text":{"type":"string"},"detail":{"type":"string"}},"required":["text"],"additionalProperties":false}}},"required":["question","choices"],"additionalProperties":false}`
	description   = "Asks the user one question and waits for the answer: they pick a choice or type an answer of their own. " +
		"Use it only for a decision that is the user's and that you can't find out yourself. " +
		"Never ask whether you may run, change or call something: Zest asks that itself, and an answer here approves nothing. " +
		"Give each choice a short `text` and, only if it helps, a `detail` of one line."
)

type Tool struct{}

var _ ports.Tool = Tool{}

type choice struct {
	Text   *string `json:"text"`
	Detail *string `json:"detail"`
}

type input struct {
	Question *string   `json:"question"`
	Choices  *[]choice `json:"choices"`
}

func (Tool) Name() string {
	return Name
}

func (Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		Name:        Name,
		Description: description,
		InputSchema: fmt.Appendf(nil, schema, domain.MinQuestionChoices, domain.MaxQuestionChoices),
		ReadOnly:    true,
		Role:        conversation.RolePlanning,
	}
}

func (Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in input
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Question == nil {
		return domain.PreparedCall{}, errors.New(`"question" is missing or null`)
	}
	if in.Choices == nil {
		return domain.PreparedCall{}, errors.New(`"choices" is missing or null`)
	}
	choices := make(permission.QuestionChoices, 0, len(*in.Choices))
	for i, c := range *in.Choices {
		if c.Text == nil {
			return domain.PreparedCall{}, fmt.Errorf(`"choices/%d/text" is missing or null`, i)
		}
		made := permission.QuestionChoice{Text: *c.Text}
		if c.Detail != nil {
			made.Detail = *c.Detail
		}
		choices = append(choices, made)
	}
	if err := domain.CheckQuestion(*in.Question, choices); err != nil {
		return domain.PreparedCall{}, err
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   Name,
		Action: permission.Action{Kind: permission.ActionQuestion, Tool: Name, Question: *in.Question, Choices: &choices},
	}, nil
}

func (Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionQuestion || call.Action.Tool != Name {
		return domain.Outcome{}, fmt.Errorf("%s tool: call %s is not a question", Name, call.CallID)
	}
	return hooks.AskUser(ctx, call.CallID, call.Action)
}
