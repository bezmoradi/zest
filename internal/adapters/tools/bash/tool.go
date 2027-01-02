package bash

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Name                  = "bash"
	maxInputBytes         = 1 << 20
	shellTimeoutSetting   = "shell.timeout_seconds"
	setupIsLost           = "this doesn't carry over to the next command: each starts a new shell in the session root\n"
	defaultTimeout        = 120 * time.Second
	defaultMaxOutputBytes = 64 << 10
	inputSchema           = `{"type":"object","properties":{"command":{"type":"string"},"background":{"type":"boolean"}},"required":["command"],"additionalProperties":false}`
	foregroundSchema      = `{"type":"object","properties":{"command":{"type":"string"}},"required":["command"],"additionalProperties":false}`
	backgroundAdvice      = " Set background to true for a command that keeps running, such as a dev server, a watcher or a long build: " +
		"it starts after the same approval, the call returns at once with the shell's ID, and the command goes on while you work. " +
		"Read what it printed with shell_output and stop it with shell_stop; Zest stops it when the session ends. " +
		"Leave its output alone: redirected to a file, it can't be read with shell_output, and reading the file needs approval each time."
	backgroundRefused = "background commands aren't available in this session: run the command without background"
	timeoutAdvice     = "; run a long command with background true and read it with shell_output"
	leftoversStopped  = "stopped: a process this command started was still running when the command ended, so Zest stopped it and it isn't running now"
	leftoversAdvice   = "; start one that has to keep running with background true"
	readAdvice        = " To look at a file or list a folder, use the read tool instead of cat, head, tail, sed -n or ls, one call per file or line range."
	editAdvice        = " To change or create a file, use the edit tool instead of sed -i, echo > or cat <<EOF."
	searchAdvice      = " To find files or text in files, use the search tool instead of grep, rg or find."
	noAskAdvice       = " Inside the project, read and search run without asking, while a bash command asks unless the allowlist covers it."
)

var shellSetup = []string{"cd", "pushd", "popd", "source", ".", "export"}

type Config struct {
	Runner         executionports.ShellRunner
	Sanitizer      contracts.Sanitizer
	SessionRoot    string
	Env            []string
	Timeout        time.Duration
	TimeoutSetting string
	MaxOutputBytes int
	ShellPath      string
	ShellVersion   string
	EditTool       bool
	Background     executionports.BackgroundShells
}

type Tool struct {
	cfg Config
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Command    *string `json:"command"`
	Background *bool   `json:"background"`
}

func New(cfg Config) *Tool {
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.MaxOutputBytes <= 0 {
		cfg.MaxOutputBytes = defaultMaxOutputBytes
	}
	return &Tool{cfg: cfg}
}

func (t *Tool) Name() string {
	return Name
}

func (t *Tool) Spec() conversation.ToolSpec {
	schema := inputSchema
	if t.cfg.Background == nil {
		schema = foregroundSchema
	}
	return conversation.ToolSpec{
		Name:        Name,
		Description: t.description(),
		InputSchema: []byte(schema),
		Native:      conversation.NativeShell,
	}
}

func (t *Tool) description() string {
	shell := "bash"
	if t.cfg.ShellVersion != "" {
		shell += " " + t.cfg.ShellVersion
	}
	if t.cfg.ShellPath != "" {
		shell += " (" + t.cfg.ShellPath + ")"
	}
	text := fmt.Sprintf("Runs a command with %s as `bash -c <command>`. "+
		"Each call starts a new shell in the session root, so a `cd` or a variable set in one call doesn't carry over to the next. "+
		"Stdin is empty, so commands can't be interactive. "+
		"The result gives the exit code, stdout and stderr; a nonzero exit code is a normal result. "+
		"Each of stdout and stderr over %s keeps only its head and tail. "+
		"A command still running after %s is stopped. "+
		"A process the command leaves running, such as with & or nohup, is stopped when the command ends.",
		shell, byteSize(eachStream(t.cfg.MaxOutputBytes)), domain.FormatDuration(t.cfg.Timeout))
	text += readAdvice
	if t.cfg.EditTool {
		text += editAdvice
	}
	text += searchAdvice + noAskAdvice
	if t.cfg.Background != nil {
		text += backgroundAdvice
	}
	return text
}

func byteSize(n int) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	if n >= 1024 && n%1024 == 0 {
		return fmt.Sprintf("%d KiB", n/1024)
	}
	return fmt.Sprintf("%d bytes", n)
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in input
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Command == nil {
		return domain.PreparedCall{}, errors.New(`"command" is missing or null`)
	}
	command := *in.Command
	if strings.TrimSpace(command) == "" {
		return domain.PreparedCall{}, errors.New(`"command" is empty`)
	}
	if strings.ContainsRune(command, 0) {
		return domain.PreparedCall{}, errors.New(`"command" contains a NUL character`)
	}
	background := in.Background != nil && *in.Background
	action := permission.Action{Kind: permission.ActionCommand, Tool: Name, Command: command, Background: background}
	if background && t.cfg.Background == nil {
		return domain.PreparedCall{}, &domain.RejectedError{Text: backgroundRefused, Action: action}
	}
	return domain.PreparedCall{CallID: callID, Tool: Name, Action: action}, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionCommand || call.Action.Tool != Name {
		return domain.Outcome{}, fmt.Errorf("bash tool: call %s is not a bash command", call.CallID)
	}
	if call.Action.Background {
		return t.cfg.startBackground(ctx, call, hooks)
	}
	hint := ""
	if t.cfg.Background != nil {
		hint = timeoutAdvice
	}
	return t.cfg.execute(ctx, "bash tool", execution.RunOptions{CallID: call.CallID, Command: call.Action.Command}, call.HardenGit, hooks, hint)
}

func (c Config) execute(ctx context.Context, what string, opts execution.RunOptions, hardenGit bool, hooks domain.ExecHooks, timeoutHint string) (domain.Outcome, error) {
	if c.Runner == nil || c.Sanitizer == nil {
		return domain.Outcome{}, fmt.Errorf("%s: runner or sanitizer not configured", what)
	}
	env := c.Env
	if hardenGit {
		hardened, err := execution.HardenGit(env)
		if err != nil {
			return domain.Outcome{
				Status:       domain.StatusFailed,
				Content:      c.Sanitizer.Sanitize("the command could not be started: " + err.Error()),
				NeverStarted: true,
				IsError:      true,
			}, nil
		}
		env = hardened
	}
	var hookErr error
	started := false
	launched := func(l execution.Launch) error {
		if hooks.Launched != nil {
			hookErr = hooks.Launched(l)
		}
		started = hookErr == nil
		return hookErr
	}
	opts.Dir, opts.Env, opts.Timeout, opts.MaxOutputBytes, opts.CaptureBytes, opts.SaveOutput = c.SessionRoot, env, c.Timeout, c.MaxOutputBytes, hooks.Capture, hooks.SaveOutput
	res, err := c.Runner.Run(ctx, opts, launched)
	if hookErr != nil {
		return domain.Outcome{}, hookErr
	}
	if errors.Is(err, execution.ErrIsolationBroken) {
		if !started {
			return domain.Outcome{}, fmt.Errorf("%s: %w", what, err)
		}
		out, _ := c.outcome(cutBack(res, c.MaxOutputBytes), c.Timeout, timeoutHint, onlySetsUpShell(opts.Command))
		out.IsError = true
		out.Content += "\n" + c.Sanitizer.Sanitize(err.Error())
		return out, fmt.Errorf("%s: %w", what, err)
	}
	if errors.Is(err, execution.ErrCleanupFailed) && started {
		out, lead := c.outcome(cutBack(res, c.MaxOutputBytes), c.Timeout, timeoutHint, onlySetsUpShell(opts.Command))
		out.IsError = true
		out.Content += "\n" + c.Sanitizer.Sanitize("the command ran, but "+err.Error())
		if hooks.Capture > 0 {
			out.Raw = c.raw(opts, res, lead)
		}
		return out, nil
	}
	if err != nil && ctx.Err() != nil {
		return domain.Outcome{
			Status:       domain.StatusCancelled,
			Content:      "cancelled: the run was cancelled before the command started",
			NeverStarted: true,
			IsError:      true,
		}, nil
	}
	if err != nil {
		why := err.Error()
		if errors.Is(err, execution.ErrProgramNotFound) {
			why = execution.MissingProgram(err, opts.Args[0])
		}
		return domain.Outcome{
			Status:       domain.StatusFailed,
			Content:      c.Sanitizer.Sanitize("the command could not be started: " + why),
			NeverStarted: true,
			IsError:      true,
		}, nil
	}
	out, lead := c.outcome(cutBack(res, c.MaxOutputBytes), c.Timeout, timeoutHint, onlySetsUpShell(opts.Command))
	if hooks.Capture > 0 {
		out.Raw = c.raw(opts, res, lead)
	}
	return out, nil
}

func onlySetsUpShell(command string) bool {
	words := strings.Fields(command)
	return len(words) > 0 && slices.Contains(shellSetup, words[0]) && !strings.ContainsAny(command, ";&|\n")
}

func cutBack(res execution.RunResult, limit int) execution.RunResult {
	res.Stdout, res.Stderr = res.Stdout.CutTo(limit), res.Stderr.CutTo(limit)
	return res
}

func (c Config) raw(opts execution.RunOptions, res execution.RunResult, lead string) *domain.RawResult {
	line := opts.Command
	if len(opts.Args) > 0 {
		line = execution.CommandLine(opts.Args)
	}
	return &domain.RawResult{
		Source:         domain.SourceCommand,
		Lead:           lead,
		MaxOutputBytes: c.MaxOutputBytes,
		Command: &domain.RawCommand{
			Line: line, TimedOut: res.TimedOut, ExitCode: res.ExitCode, HasExitCode: res.Signal == "", Signal: res.Signal,
			Stdout: rawStream(res.Stdout), Stderr: rawStream(res.Stderr),
		},
	}
}

func rawStream(c execution.Captured) domain.RawStream {
	return domain.RawStream{Head: string(c.Head), Tail: string(c.Tail), Total: c.Total}
}

func (c Config) outcome(res execution.RunResult, timeout time.Duration, timeoutHint string, setsUpShell bool) (domain.Outcome, string) {
	out := domain.Outcome{
		Status:    domain.StatusCompleted,
		Truncated: res.Stdout.Truncated() || res.Stderr.Truncated(),
	}
	if out.Truncated {
		out.OutputLines = int(res.Stdout.Lines + res.Stderr.Lines)
	}
	var b strings.Builder
	switch {
	case res.StillRuns:
		b.WriteString("exit code: none, it still runs\n")
	case res.Signal == "":
		out.ExitCode = res.ExitCode
		out.HasExitCode = true
		fmt.Fprintf(&b, "exit code: %d\n", res.ExitCode)
		if setsUpShell && res.ExitCode == 0 {
			b.WriteString(setupIsLost)
		}
	default:
		out.Signal = res.Signal
		fmt.Fprintf(&b, "exit code: none, ended by signal %s\n", res.Signal)
	}
	switch {
	case res.Cancelled:
		out.Status = domain.StatusCancelled
		out.IsError = true
		if res.StillRuns {
			b.WriteString("cancelled: the run was cancelled, but Zest couldn't stop the command\n")
			break
		}
		b.WriteString("cancelled: the run was cancelled and the command was stopped\n")
	case res.TimedOut:
		out.Status = domain.StatusTimedOut
		out.TimedOutAfter, out.TimeoutSetting = timeout, cmp.Or(c.TimeoutSetting, shellTimeoutSetting)
		out.IsError = true
		if res.StillRuns {
			fmt.Fprintf(&b, "timed out after %s, but Zest couldn't stop the command\n", domain.FormatDuration(timeout))
			break
		}
		fmt.Fprintf(&b, "timed out: the command was stopped after %s%s\n", domain.FormatDuration(timeout), timeoutHint)
	case res.StoppedLeftovers:
		b.WriteString(leftoversStopped)
		if c.Background != nil {
			b.WriteString(leftoversAdvice)
		}
		b.WriteString("\n")
	}
	lead := b.String()
	out.Hidden = c.writeStream(&b, "stdout", res.Stdout) + c.writeStream(&b, "stderr", res.Stderr)
	out.Content = strings.TrimSuffix(b.String(), "\n")
	return out, lead
}

func (c Config) writeStream(b *strings.Builder, label string, captured execution.Captured) int {
	if captured.Total == 0 {
		fmt.Fprintf(b, "%s: empty\n", label)
		return 0
	}
	if !captured.Truncated() {
		fmt.Fprintf(b, "%s:\n", label)
		return c.writeSanitized(b, lastFrames(append(append([]byte{}, captured.Head...), captured.Tail...)))
	}
	fmt.Fprintf(b, "%s (truncated: kept the first %d and the last %d of %d bytes):\n", label, len(captured.Head), len(captured.Tail), captured.Total)
	hidden := c.writeSanitized(b, lastFrames(captured.Head))
	fmt.Fprintf(b, "[... %s omitted ...]\n", domain.CountOf(int(captured.Total)-len(captured.Head)-len(captured.Tail), "byte", "bytes"))
	return hidden + c.writeSanitized(b, lastFrames(captured.Tail))
}

func (c Config) writeSanitized(b *strings.Builder, segment []byte) int {
	stream := c.Sanitizer.NewStream()
	writeLine(b, stream.Write(segment)+stream.Flush())
	return stream.Hidden()
}

func lastFrames(text []byte) []byte {
	if bytes.IndexByte(text, '\r') < 0 {
		return text
	}
	lines := bytes.SplitAfter(text, []byte("\n"))
	out := make([]byte, 0, len(text))
	for _, line := range lines {
		body, end := line, []byte(nil)
		for _, ending := range [][]byte{[]byte("\r\n"), []byte("\n")} {
			if bytes.HasSuffix(line, ending) {
				body, end = line[:len(line)-len(ending)], ending
				break
			}
		}
		frames := bytes.Split(body, []byte("\r"))
		last := frames[len(frames)-1]
		for j := len(frames) - 1; j >= 0 && len(last) == 0; j-- {
			last = frames[j]
		}
		out = append(append(out, last...), end...)
	}
	return out
}

func writeLine(b *strings.Builder, s string) {
	b.WriteString(s)
	if !strings.HasSuffix(s, "\n") {
		b.WriteString("\n")
	}
}
