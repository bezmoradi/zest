package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/extensions/wazero"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const maxExtensionToolInput = 1 << 20

type extensionTool struct {
	session   *wazero.Session
	ext       agentdomain.ActiveExtension
	holds     *permission.ExtensionHolds
	tool      agentdomain.ExtensionTool
	keys      func() []string
	sanitizer contracts.Sanitizer
}

var _ agentports.Tool = (*extensionTool)(nil)

func (t *extensionTool) Name() string {
	return permission.ExtensionToolPrefix + t.ext.Name + "__" + t.tool.Name
}

func (t *extensionTool) Spec() conversation.ToolSpec {
	role := conversation.RolePlanning
	if t.holds.BuilderOnly() {
		role = conversation.RoleHands
	}
	return conversation.ToolSpec{
		Name:        t.Name(),
		Description: conversation.MarkTags(t.tool.Description),
		InputSchema: []byte(conversation.MarkTags(string(t.tool.InputSchema))),
		ReadOnly:    true,
		Role:        role,
		Build:       t.ext.SHA256,
	}
}

type hookKeeper struct {
	hooks agentdomain.DoorHooks
}

var _ agentports.DoorKeeper = hookKeeper{}

func (k hookKeeper) Exec(ctx context.Context, scope agentdomain.DoorScope, x agentdomain.DoorExec) (agentdomain.DoorExecResult, error) {
	return k.hooks.Exec(ctx, scope, x)
}

func (k hookKeeper) File(ctx context.Context, scope agentdomain.DoorScope, f agentdomain.DoorFile) (agentdomain.DoorFileAnswer, error) {
	return k.hooks.File(ctx, scope, f)
}

func (k hookKeeper) Model(ctx context.Context, scope agentdomain.DoorScope, m agentdomain.DoorModel) (agentdomain.DoorModelResult, error) {
	return k.hooks.Model(ctx, scope, m)
}

func (k hookKeeper) Ask(ctx context.Context, scope agentdomain.DoorScope, q agentdomain.DoorQuestion) (agentdomain.DoorAnswer, error) {
	return k.hooks.Ask(ctx, scope, q)
}

func (k hookKeeper) Record(ctx context.Context, scope agentdomain.DoorScope, use agentdomain.DoorUse) error {
	return k.hooks.Record(ctx, scope, use)
}

func doorKeeperOf(hooks agentdomain.DoorHooks) agentports.DoorKeeper {
	if hooks.Exec == nil || hooks.File == nil || hooks.Model == nil || hooks.Ask == nil || hooks.Record == nil {
		return nil
	}
	return hookKeeper{hooks: hooks}
}

func (t *extensionTool) Prepare(_ context.Context, callID string, input []byte) (agentdomain.PreparedCall, error) {
	if len(input) > maxExtensionToolInput {
		return agentdomain.PreparedCall{}, fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(input), maxExtensionToolInput)
	}
	var object map[string]jsontext.Value
	if err := json.Unmarshal(input, &object); err != nil || object == nil {
		return agentdomain.PreparedCall{}, errors.New("the input must be one JSON object, with no repeated member and valid UTF-8")
	}
	return agentdomain.PreparedCall{
		CallID: callID,
		Tool:   t.Name(),
		Action: permission.Action{Kind: permission.ActionExtension, Tool: t.Name(), Extension: permission.ExtensionCall{Entry: t.ext.Name, SHA256: t.ext.SHA256, Tool: t.tool.Name, Input: string(input), Holds: t.holds}},
	}, nil
}

func (t *extensionTool) Execute(ctx context.Context, call agentdomain.PreparedCall, hooks agentdomain.ExecHooks) (agentdomain.Outcome, error) {
	x := call.Action.Extension
	if call.Action.Kind != permission.ActionExtension || call.Action.Tool != t.Name() || x.Entry != t.ext.Name || x.Tool != t.tool.Name {
		return agentdomain.Outcome{}, fmt.Errorf("extension tool %s: call %s is not one of its calls", t.Name(), call.CallID)
	}
	started := time.Now()
	run := agentdomain.ExtensionRun{Entry: t.ext.Name, SHA256: t.ext.SHA256, Kind: agentdomain.KindTool, Tool: t.tool.Name, CallID: call.CallID, Status: agentdomain.RunPassed, InBytes: int64(len(x.Input))}
	var text string
	var isError bool
	var err error
	if t.ext.Unavailable != "" {
		err = &agentdomain.RunError{Reason: agentdomain.ReasonNotStarted, Detail: "it didn't start: " + t.ext.Unavailable}
	} else {
		text, isError, err = t.session.CallTool(ctx, hooks.Scope, doorKeeperOf(hooks.Doors), t.ext, t.tool.Name, agentdomain.HideKeys(x.Input, t.keys()))
	}
	run.Duration = time.Since(started)
	if err != nil {
		failure, ok := errors.AsType[*agentdomain.RunError](err)
		if !ok {
			return agentdomain.Outcome{}, err
		}
		run.Status, run.Reason, run.Detail = agentdomain.RunFailed, failure.Reason, agentdomain.ExtensionShown(agentdomain.HideAsShown(failure.Detail, func(text string) string { return agentdomain.HideKeys(text, t.keys()) }, t.sanitizer.Sanitize))
		why := t.sanitizer.Sanitize(run.Detail)
		return agentdomain.Outcome{
			Status:       agentdomain.StatusFailed,
			MayHaveRun:   failure.Started() && x.Changes(),
			NeverStarted: !failure.Started(),
			Content:      fmt.Sprintf("the tool %s of the extension %s failed (%s: %s), so it has no result", t.tool.Name, t.ext.Name, run.Reason, why),
			Summary:      why,
			IsError:      true,
			Extension:    &run,
		}, nil
	}
	run.OutBytes = int64(len(text))
	return agentdomain.Outcome{Status: agentdomain.StatusCompleted, Content: t.sanitizer.Sanitize(text), IsError: isError, Extension: &run}, nil
}
