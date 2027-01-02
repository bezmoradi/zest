package bash

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	ShellOutputName   = "shell_output"
	ShellStopName     = "shell_stop"
	maxWaitSeconds    = 60
	steeredWait       = "Stopped waiting because the user sent a message; it comes next."
	shellStopSchema   = `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`
	shellOutputSchema = `{"type":"object","properties":{"id":{"type":"string"},"wait_seconds":{"type":"integer","minimum":1,"maximum":60}},"required":["id"],"additionalProperties":false}`
	shellInputBytes   = 4 << 10
	shellStopAbout    = "Stops a background shell started with bash and background true, with all the processes it started: SIGTERM, then SIGKILL after 2 seconds. The result gives what it printed since the last read. It runs without asking."
	noNewOutput       = "[no new output]"
)

const shellOutputAbout = "Gives what a background shell, started with bash and background true, printed since the last read, stdout and stderr together, and whether it still runs or how it ended. " +
	"It returns at once, unless `wait_seconds` (1 to %d) is set: then it waits until the shell ends, that many seconds pass or the user sends a message, and gives everything printed meanwhile; use it instead of sleep. " +
	"To wait on a long command, use 60 and read again only when it returns; for a line you expect soon, such as a server saying it is ready, use a few seconds. " +
	"A read gives at most the last %s of what is new and says how much older output it left out; the shell keeps at most its last %s. It runs without asking."

var shellID = regexp.MustCompile(`^bg[0-9]{1,9}$`)

type stopInput struct {
	ID *string `json:"id"`
}

type outputInput struct {
	stopInput
	Wait *int `json:"wait_seconds"`
}

func (c Config) startBackground(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if c.Background == nil || c.Sanitizer == nil {
		return domain.Outcome{}, errors.New("bash tool: background shells or sanitizer not configured")
	}
	env := c.Env
	if call.HardenGit {
		hardened, err := execution.HardenGit(env)
		if err != nil {
			return domain.Outcome{Status: domain.StatusFailed, Content: c.Sanitizer.Sanitize("the command could not be started: " + err.Error()), IsError: true, NeverStarted: true}, nil
		}
		env = hardened
	}
	opts := execution.RunOptions{CallID: call.CallID, Command: call.Action.Command, Dir: c.SessionRoot, Env: env, Ended: hooks.Ended}
	var hookErr error
	launched := func(l execution.Launch) error {
		if hooks.Launched != nil {
			hookErr = hooks.Launched(l)
		}
		return hookErr
	}
	shell, err := c.Background.Start(ctx, opts, launched)
	if hookErr != nil {
		return domain.Outcome{}, hookErr
	}
	if err != nil {
		return domain.Outcome{Status: domain.StatusFailed, Content: c.Sanitizer.Sanitize("the command could not be started: " + err.Error()), IsError: true, NeverStarted: true}, nil
	}
	return domain.Outcome{
		Status:    domain.StatusCompleted,
		Content:   fmt.Sprintf("Started in the background as %s (process group %d). Read its output with shell_output and stop it with shell_stop; Zest stops it when the session ends.", shell.ID, shell.PGID),
		WithoutID: "Started in the background.",
		Summary:   "started in the background as " + shell.ID,
	}, nil
}

type ShellTool struct {
	name      string
	shells    executionports.BackgroundShells
	sanitizer func(string) string
	readBytes int
	watcher   *Watcher
}

var _ ports.Tool = (*ShellTool)(nil)

func NewShellOutput(shells executionports.BackgroundShells, sanitize func(string) string, maxOutputBytes int) *ShellTool {
	return &ShellTool{name: ShellOutputName, shells: shells, sanitizer: sanitize, readBytes: eachStream(maxOutputBytes)}
}

func NewShellStop(shells executionports.BackgroundShells, sanitize func(string) string, maxOutputBytes int, watcher *Watcher) *ShellTool {
	return &ShellTool{name: ShellStopName, shells: shells, sanitizer: sanitize, readBytes: eachStream(maxOutputBytes), watcher: watcher}
}

func eachStream(maxOutputBytes int) int {
	return maxOutputBytes / 4 * 2
}

func (t *ShellTool) Name() string {
	return t.name
}

func (t *ShellTool) Spec() conversation.ToolSpec {
	if t.name == ShellStopName {
		return conversation.ToolSpec{Name: t.name, Description: shellStopAbout, InputSchema: []byte(shellStopSchema)}
	}
	return conversation.ToolSpec{Name: t.name, Description: fmt.Sprintf(shellOutputAbout, maxWaitSeconds, byteSize(t.readBytes), byteSize(execution.BackgroundBufferBytes)), InputSchema: []byte(shellOutputSchema), ReadOnly: true}
}

func (t *ShellTool) operation() string {
	if t.name == ShellStopName {
		return permission.ShellStop
	}
	return permission.ShellOutput
}

func (t *ShellTool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in outputInput
	var dest any = &in
	if t.name == ShellStopName {
		dest = &in.stopInput
	}
	if err := toolinput.Decode(raw, shellInputBytes, dest); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.ID == nil {
		return domain.PreparedCall{}, errors.New(`"id" is missing or null`)
	}
	var wait time.Duration
	if in.Wait != nil {
		if *in.Wait < 1 || *in.Wait > maxWaitSeconds {
			return domain.PreparedCall{}, fmt.Errorf(`"wait_seconds" must be from 1 to %d`, maxWaitSeconds)
		}
		wait = time.Duration(*in.Wait) * time.Second
	}
	id := *in.ID
	action := permission.Action{Kind: permission.ActionShell, Tool: t.name, Shell: permission.ShellOp{Operation: t.operation(), ID: id, Wait: wait}}
	if !shellID.MatchString(id) || !t.shells.Has(id) {
		return domain.PreparedCall{}, noShell(t.name, id, action, t.sanitizer)
	}
	return domain.PreparedCall{CallID: callID, Tool: t.name, Action: action}, nil
}

func noShell(tool, id string, action permission.Action, sanitize func(string) string) error {
	reason := sanitize("no background shell " + id + " in this session; bash with background true starts one and gives its ID")
	return &domain.RejectedError{Text: tool + " refused: " + reason, Reason: reason, Action: action}
}

func (t *ShellTool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	a := call.Action
	if a.Kind != permission.ActionShell || a.Tool != t.name {
		return domain.Outcome{}, fmt.Errorf("%s: call %s is not a %s call", t.name, call.CallID, t.name)
	}
	var out execution.ShellOutput
	var err error
	var head string
	if a.Shell.Operation == permission.ShellStop {
		t.watcher.unwatch(a.Shell.ID)
		out, err = t.shells.Stop(a.Shell.ID)
		head = "Stopped " + a.Shell.ID + "."
		if err == nil && out.Shell.End != "" && !strings.HasPrefix(out.Shell.End, "stopped") {
			head = a.Shell.ID + " had already ended: " + out.Shell.End + "."
		}
	} else {
		var steered bool
		out, steered, err = t.output(ctx, a.Shell, hooks.Steered)
		if ctx.Err() != nil {
			return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled while shell_output waited", IsError: true}, nil
		}
		head = fmt.Sprintf("%s is still running after %d s.", a.Shell.ID, int(time.Since(out.Shell.Started)/time.Second))
		if !out.Shell.Running {
			head = a.Shell.ID + " ended: " + out.Shell.End + "."
		} else if steered {
			head += " " + steeredWait
		}
	}
	if err != nil {
		return domain.Outcome{Status: domain.StatusFailed, Content: t.sanitizer(t.name + " failed: " + err.Error()), Summary: t.sanitizer(err.Error()), IsError: true}, nil
	}
	if extra := len(out.Text) - t.readBytes; extra > 0 {
		out.Text = out.Text[extra:]
		out.Dropped += int64(extra)
	}
	lead := head + "\n\n"
	if out.Dropped > 0 {
		lead += fmt.Sprintf("[%s of older output left out: a read gives at most the last %s of new output]\n", domain.CountOf(int(out.Dropped), "byte", "bytes"), byteSize(t.readBytes))
	}
	body := string(lastFrames([]byte(out.Text)))
	if body == "" {
		body = noNewOutput
	}
	result := domain.Outcome{
		Status:    domain.StatusCompleted,
		Content:   t.sanitizer(lead + body),
		Truncated: out.Dropped > 0,
		Summary:   t.summary(out),
	}
	if hooks.Capture > 0 {
		result.Raw = &domain.RawResult{
			Source:         domain.SourceBackground,
			Lead:           t.sanitizer(lead),
			MaxOutputBytes: t.readBytes,
			Background: &domain.RawBackground{
				ShellID: out.Shell.ID, Line: out.Shell.Command, Running: out.Shell.Running,
				ExitCode: out.Shell.Exit.Code, HasExitCode: out.Shell.Exit.HasCode, Signal: out.Shell.Exit.Signal,
				Output: domain.WholeStream(out.Text), LeftOutBytes: out.Dropped,
			},
		}
	}
	return result, nil
}

func (t *ShellTool) output(ctx context.Context, op permission.ShellOp, steer <-chan struct{}) (execution.ShellOutput, bool, error) {
	steered := false
	if op.Wait > 0 {
		done, err := t.shells.Done(op.ID)
		if err != nil {
			return execution.ShellOutput{}, false, err
		}
		timer := time.NewTimer(op.Wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return execution.ShellOutput{}, false, nil
		case <-done:
		case <-timer.C:
		case <-steer:
			steered = true
		}
	}
	out, err := t.shells.Output(op.ID)
	return out, steered, err
}

func (t *ShellTool) summary(out execution.ShellOutput) string {
	state := "running"
	if !out.Shell.Running {
		state = out.Shell.End
	}
	return fmt.Sprintf("%s, %s, %s", out.Shell.ID, state, domain.CountOf(len(out.Text), "byte", "bytes"))
}
