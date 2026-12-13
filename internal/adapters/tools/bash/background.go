package bash

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	shellOutputName  = "shell_output"
	shellStopName    = "shell_stop"
	shellInputSchema = `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`
	shellInputBytes  = 4 << 10
	shellOutputAbout = "Gives what a background shell, started with bash and background true, printed since the last read, stdout and stderr together, and whether it still runs or how it ended. A read gives at most the last 32 KiB of what is new and says how much older output it left out; the shell keeps at most its last 1 MiB. It runs without asking."
	shellStopAbout   = "Stops a background shell started with bash and background true, with all the processes it started: SIGTERM, then SIGKILL after 2 seconds. The result gives what it printed since the last read. It runs without asking."
	noNewOutput      = "[no new output]"
)

var shellID = regexp.MustCompile(`^bg[0-9]{1,9}$`)

func (c Config) startBackground(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if c.Background == nil || c.Sanitizer == nil {
		return domain.Outcome{}, errors.New("bash tool: background shells or sanitizer not configured")
	}
	env := c.Env
	if call.HardenGit {
		hardened, err := execution.HardenGit(env)
		if err != nil {
			return domain.Outcome{Status: domain.StatusFailed, Content: c.Sanitizer.Sanitize("the command could not be started: " + err.Error()), IsError: true}, nil
		}
		env = hardened
	}
	opts := execution.RunOptions{CallID: call.CallID, Command: call.Action.Command, Dir: c.SessionRoot, Env: env}
	var hookErr error
	launched := func(l execution.Launch) error {
		if hooks.Launched != nil {
			hookErr = hooks.Launched(l)
		}
		return hookErr
	}
	shell, err := c.Background.Start(ctx, opts, launched)
	if hookErr != nil {
		return domain.Outcome{}, fmt.Errorf("bash tool: launch hook: %w", hookErr)
	}
	if err != nil {
		return domain.Outcome{Status: domain.StatusFailed, Content: c.Sanitizer.Sanitize("the command could not be started: " + err.Error()), IsError: true}, nil
	}
	return domain.Outcome{
		Status:  domain.StatusCompleted,
		Content: fmt.Sprintf("Started in the background as %s (process group %d). Read its output with shell_output and stop it with shell_stop; Zest stops it when the session ends.", shell.ID, shell.PGID),
		Summary: "started in the background as " + shell.ID,
	}, nil
}

type ShellTool struct {
	name      string
	shells    executionports.BackgroundShells
	sanitizer func(string) string
}

var _ ports.Tool = (*ShellTool)(nil)

func NewShellOutput(shells executionports.BackgroundShells, sanitize func(string) string) *ShellTool {
	return &ShellTool{name: shellOutputName, shells: shells, sanitizer: sanitize}
}

func NewShellStop(shells executionports.BackgroundShells, sanitize func(string) string) *ShellTool {
	return &ShellTool{name: shellStopName, shells: shells, sanitizer: sanitize}
}

func (t *ShellTool) Name() string {
	return t.name
}

func (t *ShellTool) Spec() conversation.ToolSpec {
	about := shellOutputAbout
	if t.name == shellStopName {
		about = shellStopAbout
	}
	return conversation.ToolSpec{Name: t.name, Description: about, InputSchema: []byte(shellInputSchema)}
}

func (t *ShellTool) operation() string {
	if t.name == shellStopName {
		return permission.ShellStop
	}
	return permission.ShellOutput
}

func (t *ShellTool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > shellInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("%s input is %d bytes, over the %d-byte limit", t.name, len(raw), shellInputBytes)
	}
	var in struct {
		ID *string `json:"id"`
	}
	if err := json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)); err != nil {
		return domain.PreparedCall{}, fmt.Errorf("%s input is not valid: %w", t.name, err)
	}
	if in.ID == nil {
		return domain.PreparedCall{}, fmt.Errorf(`%s input is not valid: "id" is missing or null`, t.name)
	}
	id := *in.ID
	if !shellID.MatchString(id) || !t.shells.Has(id) {
		return domain.PreparedCall{}, &domain.RejectedError{Text: t.sanitizer(fmt.Sprintf("%s refused: no background shell %s in this session; bash with background true starts one and gives its ID", t.name, id))}
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   t.name,
		Action: permission.Action{Kind: permission.ActionShell, Tool: t.name, Shell: permission.ShellOp{Operation: t.operation(), ID: id}},
	}, nil
}

func (t *ShellTool) Execute(_ context.Context, call domain.PreparedCall, _ domain.ExecHooks) (domain.Outcome, error) {
	a := call.Action
	if a.Kind != permission.ActionShell || a.Tool != t.name {
		return domain.Outcome{}, fmt.Errorf("%s: call %s is not a %s call", t.name, call.CallID, t.name)
	}
	var out execution.ShellOutput
	var err error
	var head string
	if a.Shell.Operation == permission.ShellStop {
		out, err = t.shells.Stop(a.Shell.ID)
		head = "Stopped " + a.Shell.ID + "."
		if err == nil && out.Shell.End != "" && !strings.HasPrefix(out.Shell.End, "stopped") {
			head = a.Shell.ID + " had already ended: " + out.Shell.End + "."
		}
	} else {
		out, err = t.shells.Output(a.Shell.ID)
		head = a.Shell.ID + " is still running."
		if !out.Shell.Running {
			head = a.Shell.ID + " ended: " + out.Shell.End + "."
		}
	}
	if err != nil {
		return domain.Outcome{Status: domain.StatusFailed, Content: t.sanitizer(t.name + " failed: " + err.Error()), IsError: true}, nil
	}
	body := out.Text
	if body == "" {
		body = noNewOutput
	}
	if out.Dropped > 0 {
		body = fmt.Sprintf("[%d bytes of older output left out]\n", out.Dropped) + body
	}
	return domain.Outcome{
		Status:    domain.StatusCompleted,
		Content:   t.sanitizer(head + "\n\n" + body),
		Truncated: out.Dropped > 0,
		Summary:   t.summary(out),
	}, nil
}

func (t *ShellTool) summary(out execution.ShellOutput) string {
	state := "running"
	if !out.Shell.Running {
		state = out.Shell.End
	}
	return fmt.Sprintf("%s, %s, %s", out.Shell.ID, state, sizeOf(len(out.Text)))
}

func sizeOf(n int) string {
	if n == 1 {
		return "1 byte"
	}
	return fmt.Sprintf("%d bytes", n)
}
