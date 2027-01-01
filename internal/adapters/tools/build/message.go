package build

import (
	"context"
	"fmt"
	"strconv"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const messageAbout = "Refused unless builder mode is on and a build that said started is still at work. In builder mode, corrects or adds to the builder's task while it works: the builder reads the text before its next step. " +
	"Use it when the user changes what they want, and say exactly what changes. It answers waiting, or too late when the builder had already finished; the report then says which corrections the builder read. It can't stop the builder: the user does that with Ctrl+C."

var messageSchema = `{"type":"object","properties":{"text":{"type":"string","minLength":1,"maxLength":` + strconv.Itoa(domain.MaxCorrectionRunes) + `,"description":"What changes in the builder's task."}},"required":["text"],"additionalProperties":false}`

type MessageTool struct {
	sanitizer contracts.Sanitizer
}

var _ ports.Tool = (*MessageTool)(nil)

type messageInput struct {
	Text *string `json:"text"`
}

func (t *MessageTool) Name() string {
	return domain.BuildMessageTool
}

func (t *MessageTool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: domain.BuildMessageTool, Description: messageAbout, InputSchema: []byte(messageSchema), ReadOnly: true, Role: conversation.RoleOrchestrating}
}

func (t *MessageTool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in messageInput
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if err := text("text", in.Text); err != nil {
		return domain.PreparedCall{}, err
	}
	if n := len([]rune(*in.Text)); n > domain.MaxCorrectionRunes {
		return domain.PreparedCall{}, fmt.Errorf(`"text" is %d characters, over the limit of %d`, n, domain.MaxCorrectionRunes)
	}
	action := permission.Action{Kind: permission.ActionBuildMessage, Tool: domain.BuildMessageTool, Task: *in.Text}
	return domain.PreparedCall{CallID: callID, Tool: domain.BuildMessageTool, Action: action}, nil
}

func (t *MessageTool) Execute(_ context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionBuildMessage {
		return domain.Outcome{}, fmt.Errorf("build_message tool: call %s is not a build_message call", call.CallID)
	}
	if hooks.Correct == nil {
		return refused(domain.NoBuilderAtWork), nil
	}
	answer := hooks.Correct(t.sanitizer.Sanitize(call.Action.Task))
	if answer == domain.NoBuilderAtWork {
		return refused(answer), nil
	}
	return domain.Outcome{Status: domain.StatusCompleted, Content: answer, Summary: answer}, nil
}

func refused(why string) domain.Outcome {
	return domain.Outcome{Status: domain.StatusFailed, Content: why, IsError: true, Summary: why}
}
