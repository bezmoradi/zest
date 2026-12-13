package explore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	name             = "explore"
	maxInputBytes    = 64 << 10
	maxQuestionRunes = 4000
	inputSchema      = `{"type":"object","properties":{"question":{"type":"string"}},"required":["question"],"additionalProperties":false}`
	descriptionStart = "Asks a read-only helper one question about the project, such as where something is defined or how a part works. " +
		"The helper starts with an empty conversation of its own, looks through the files with read and search, and returns only its answer, " +
		"so the files it reads don't fill this conversation. It can't edit files, run commands or read outside the project, and it never asks the user. " +
		"Use it for a question that needs several files to answer"
	descriptionEnd = ". Write the question so it stands on its own: the helper sees nothing of this conversation. It costs tokens like any request."
)

type Tool struct {
	sanitizer   contracts.Sanitizer
	description string
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Question *string `json:"question"`
}

func New(sanitizer contracts.Sanitizer, readTool, searchTool bool) (*Tool, error) {
	if sanitizer == nil {
		return nil, errors.New("explore tool: no sanitizer")
	}
	var instead []string
	if readTool {
		instead = append(instead, "for one known file, use read")
	}
	if searchTool {
		instead = append(instead, "for one search, use search")
	}
	text := descriptionStart
	if len(instead) > 0 {
		text += "; " + strings.Join(instead, ", and ")
	}
	return &Tool{sanitizer: sanitizer, description: text + descriptionEnd}, nil
}

func (t *Tool) Name() string {
	return name
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: name, Description: t.description, InputSchema: []byte(inputSchema)}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > maxInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(raw), maxInputBytes)
	}
	var in input
	if err := toolinput.Decode(raw, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	switch {
	case in.Question == nil:
		return domain.PreparedCall{}, errors.New(`"question" is missing or null`)
	case strings.TrimSpace(*in.Question) == "":
		return domain.PreparedCall{}, errors.New(`"question" is empty`)
	case strings.ContainsRune(*in.Question, 0):
		return domain.PreparedCall{}, errors.New(`"question" contains a NUL character`)
	case len([]rune(*in.Question)) > maxQuestionRunes:
		return domain.PreparedCall{}, fmt.Errorf(`"question" is longer than %d characters`, maxQuestionRunes)
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   name,
		Action: permission.Action{Kind: permission.ActionExplore, Tool: name, Question: *in.Question},
	}, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionExplore || call.Action.Tool != name {
		return domain.Outcome{}, fmt.Errorf("explore tool: call %s is not an explore call", call.CallID)
	}
	if hooks.Explore == nil {
		return domain.Outcome{}, fmt.Errorf("explore tool: call %s has no helper to run", call.CallID)
	}
	result := hooks.Explore(ctx, call.CallID, call.Action.Question)
	summary := t.sanitizer.Sanitize(result.Summary())
	switch result.End.Reason {
	case domain.EndCancelled:
		return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled while the explore helper worked", IsError: true}, nil
	case domain.EndFinished, domain.EndLimit:
		answer := strings.TrimSpace(result.Answer)
		if answer == "" {
			answer = "[the explore helper ended without an answer]"
		}
		if note := result.LimitNote(); note != "" {
			answer += "\n\n" + note
		}
		return domain.Outcome{Status: domain.StatusCompleted, Content: t.sanitizer.Sanitize(answer), Summary: summary}, nil
	}
	text := "explore failed: the helper's run ended with " + result.End.Reason.String()
	if result.End.Message != "" {
		text += ": " + result.End.Message
	}
	return domain.Outcome{Status: domain.StatusFailed, Content: t.sanitizer.Sanitize(text), IsError: true, Summary: summary}, nil
}
