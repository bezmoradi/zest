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
	Name             = "explore"
	name             = Name
	maxInputBytes    = 64 << 10
	maxQuestionRunes = 4000
	inputSchema      = `{"type":"object","properties":{"question":{"type":"string"},"helper":{"type":"string"},"close":{"type":"string"}},"additionalProperties":false}`
	descriptionStart = "Asks a read-only helper a question about the project, such as where something is defined or how a part works. " +
		"A question without helper starts a new helper with an empty conversation of its own; it looks through the files with read and search, and returns only its answer, " +
		"so the files it reads don't fill this conversation. It can't edit files, run commands or read outside the project, and it never asks the user. " +
		"Use it for a question that needs several files to answer; for one known file, use read, and for one search, use search. "
	descriptionEnd = "Write the question so it stands on its own: the helper sees nothing of this conversation. " +
		"Several explore calls in one reply run at the same time. " +
		"Each answer names its helper, such as explore-2. The helper stays open with what it has read: send it a follow-up with helper and question, and it answers from its own conversation without reading the same files again. " +
		"Close a helper with close and its ID as soon as you have what you need from it; every helper still open closes when this run ends, and a closed helper takes no more questions. " +
		"Each question costs tokens like any request, and a follow-up resends that helper's conversation."
)

type Tool struct {
	sanitizer   contracts.Sanitizer
	description string
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Question *string `json:"question"`
	Helper   *string `json:"helper"`
	Close    *string `json:"close"`
}

func New(sanitizer contracts.Sanitizer) (*Tool, error) {
	if sanitizer == nil {
		return nil, errors.New("explore tool: no sanitizer")
	}
	return &Tool{sanitizer: sanitizer, description: descriptionStart + descriptionEnd}, nil
}

func (t *Tool) Name() string {
	return name
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: name, Description: t.description, InputSchema: []byte(inputSchema), ReadOnly: true, Role: conversation.RolePlanning}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > maxInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(raw), maxInputBytes)
	}
	var in input
	if err := toolinput.Decode(raw, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Close != nil {
		if in.Question != nil || in.Helper != nil {
			return domain.PreparedCall{}, errors.New(`"close" goes alone, without "question" or "helper"`)
		}
		id, err := helperID("close", *in.Close)
		if err != nil {
			return domain.PreparedCall{}, err
		}
		return prepared(callID, permission.Action{Kind: permission.ActionExplore, Tool: name, Helper: id, HelperOp: permission.HelperClose}), nil
	}
	if err := checkQuestion(in.Question); err != nil {
		return domain.PreparedCall{}, err
	}
	action := permission.Action{Kind: permission.ActionExplore, Tool: name, Question: *in.Question}
	if in.Helper != nil {
		id, err := helperID("helper", *in.Helper)
		if err != nil {
			return domain.PreparedCall{}, err
		}
		action.Helper, action.HelperOp = id, permission.HelperFollowUp
	}
	return prepared(callID, action), nil
}

func prepared(callID string, action permission.Action) domain.PreparedCall {
	return domain.PreparedCall{CallID: callID, Tool: name, Action: action}
}

func checkQuestion(q *string) error {
	switch {
	case q == nil:
		return errors.New(`"question" is missing or null`)
	case strings.TrimSpace(*q) == "":
		return errors.New(`"question" is empty`)
	case strings.ContainsRune(*q, 0):
		return errors.New(`"question" contains a NUL character`)
	case len([]rune(*q)) > maxQuestionRunes:
		return fmt.Errorf(`"question" is longer than %d characters`, maxQuestionRunes)
	}
	return nil
}

func helperID(field, id string) (string, error) {
	if _, ok := domain.ExploreHelperNumber(id); !ok {
		return "", fmt.Errorf(`%q must be a helper's ID from an earlier explore answer, such as "explore-2"`, field)
	}
	return id, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionExplore || call.Action.Tool != name {
		return domain.Outcome{}, fmt.Errorf("explore tool: call %s is not an explore call", call.CallID)
	}
	if hooks.Explore == nil {
		return domain.Outcome{}, fmt.Errorf("explore tool: call %s has no helper to run", call.CallID)
	}
	result := hooks.Explore(ctx, call.CallID, call.Action)
	out := t.outcome(call, hooks, result)
	if result.Helper != "" {
		out.WithoutID = strings.ReplaceAll(out.Content, result.Helper, "the helper")
	}
	out.Took, out.CostMicroUSD = result.Took, result.Cost
	return out, nil
}

func (t *Tool) outcome(call domain.PreparedCall, hooks domain.ExecHooks, result domain.ExploreResult) domain.Outcome {
	if result.Refused != "" {
		return domain.Outcome{Status: domain.StatusFailed, Content: t.sanitizer.Sanitize(result.Refused), IsError: true, Summary: t.sanitizer.Sanitize(result.Refused)}
	}
	summary := t.sanitizer.Sanitize(result.Summary())
	if result.Op == permission.HelperClose {
		return domain.Outcome{Status: domain.StatusCompleted, Content: "closed " + result.Helper, Summary: summary}
	}
	switch result.End.Reason {
	case domain.EndCancelled:
		return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled while " + result.Helper + " worked", IsError: true}
	case domain.EndFinished, domain.EndLimit:
		answer := strings.TrimSpace(result.Answer)
		shown := answer
		if shown == "" {
			shown = "[" + result.Helper + " ended without an answer]"
		}
		trail := "\n"
		if note := result.LimitNote(); note != "" {
			trail += note + "\n\n"
		}
		trail += result.Footer()
		out := domain.Outcome{Status: domain.StatusCompleted, Content: t.sanitizer.Sanitize(shown + "\n" + trail), Summary: summary}
		if hooks.Capture > 0 {
			out.Raw = &domain.RawResult{
				Source:         domain.SourceExplore,
				Trail:          t.sanitizer.Sanitize(trail),
				MaxOutputBytes: domain.FilterOutputCap,
				Explore:        &domain.RawExplore{Helper: result.Helper, Question: call.Action.Question, Answer: domain.WholeStream(answer)},
			}
		}
		return out
	}
	text := "explore failed: " + result.Helper + "'s run ended with " + result.End.Reason.String()
	if result.End.Message != "" {
		text += ": " + result.End.Message
	}
	return domain.Outcome{Status: domain.StatusFailed, Content: t.sanitizer.Sanitize(text), IsError: true, Summary: summary}
}
