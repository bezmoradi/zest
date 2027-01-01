package bash

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type Hooks struct {
	cfg Config
}

var _ ports.HookRunner = (*Hooks)(nil)

type hookInput struct {
	Event     string         `json:"hook_event_name"`
	SessionID string         `json:"session_id"`
	Cwd       string         `json:"cwd"`
	Tool      string         `json:"tool_name,omitzero"`
	CallID    string         `json:"tool_use_id,omitzero"`
	ToolInput jsontext.Value `json:"tool_input,omitzero"`
	Action    *hookAction    `json:"action,omitzero"`
	Extension string         `json:"extension,omitzero"`
}

type hookAction struct {
	Kind        string       `json:"kind"`
	Command     string       `json:"command,omitzero"`
	Path        string       `json:"path,omitzero"`
	RealPath    string       `json:"real_path,omitzero"`
	Location    string       `json:"location,omitzero"`
	Pattern     string       `json:"pattern,omitzero"`
	Query       string       `json:"query,omitzero"`
	Question    string       `json:"question,omitzero"`
	Helper      string       `json:"helper,omitzero"`
	Background  bool         `json:"background,omitzero"`
	Operation   string       `json:"operation,omitzero"`
	ID          string       `json:"id,omitzero"`
	WaitSeconds int          `json:"wait_seconds,omitzero"`
	Create      bool         `json:"create,omitzero"`
	OldText     *string      `json:"old_text,omitzero"`
	NewText     *string      `json:"new_text,omitzero"`
	Skill       string       `json:"skill,omitzero"`
	File        string       `json:"file,omitzero"`
	Offset      int          `json:"offset,omitzero"`
	Limit       int          `json:"limit,omitzero"`
	Page        int          `json:"page,omitzero"`
	Server      string       `json:"server,omitzero"`
	Name        string       `json:"name,omitzero"`
	Args        string       `json:"arguments,omitzero"`
	Text        *string      `json:"text,omitzero"`
	Task        string       `json:"task,omitzero"`
	Choices     []hookChoice `json:"choices,omitzero"`
	Tasks       []hookTask   `json:"tasks,omitzero"`
	Fresh       bool         `json:"fresh,omitzero"`
}

type hookChoice struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitzero"`
}

type hookTask struct {
	ID       string `json:"id"`
	Task     string `json:"task"`
	DoneWhen string `json:"done_when"`
}

var locationNames = map[permission.Location]string{
	permission.LocationInside:    "inside",
	permission.LocationOutside:   "outside",
	permission.LocationProtected: "protected",
}

func NewHooks(cfg Config) *Hooks {
	if cfg.MaxOutputBytes <= 0 {
		cfg.MaxOutputBytes = defaultMaxOutputBytes
	}
	return &Hooks{cfg: cfg}
}

func (h *Hooks) Run(ctx context.Context, hook domain.Hook, in domain.HookInput) (domain.HookRun, error) {
	if h.cfg.Runner == nil || h.cfg.Sanitizer == nil {
		return domain.HookRun{}, errors.New("hook runner: runner or sanitizer not configured")
	}
	stdin, err := encodeHookInput(in)
	if err != nil {
		return domain.HookRun{}, err
	}
	callID := "hook-" + string(hook.Event)
	if in.CallID != "" {
		callID = in.CallID + "-hook"
	}
	res, err := h.cfg.Runner.Run(ctx, execution.RunOptions{
		CallID:         callID,
		Args:           hook.Command,
		Stdin:          stdin,
		Dir:            h.cfg.SessionRoot,
		Env:            append(slices.Clone(h.cfg.Env), execution.StartedByHook+"="+string(hook.Event)),
		Timeout:        hook.Timeout,
		MaxOutputBytes: h.cfg.MaxOutputBytes,
	}, nil)
	cleanup := ""
	switch {
	case errors.Is(err, execution.ErrIsolationBroken):
		return domain.HookRun{}, err
	case errors.Is(err, execution.ErrCleanupFailed):
		cleanup = "\n" + h.cfg.Sanitizer.Sanitize("the hook ran, but "+err.Error())
	case err != nil && ctx.Err() != nil:
		return domain.HookRun{Status: domain.HookCancelled, Output: "cancelled: the run was cancelled before the hook started"}, nil
	case errors.Is(err, execution.ErrProgramNotFound):
		return domain.HookRun{Status: domain.HookNotStarted, Why: execution.StartReason(err, hook.Command[0]), Output: h.cfg.Sanitizer.Sanitize("couldn't start: " + execution.MissingProgram(err, hook.Command[0]))}, nil
	case err != nil:
		return domain.HookRun{Status: domain.HookNotStarted, Why: h.cfg.Sanitizer.Sanitize(execution.StartReason(err, hook.Command[0])), Output: h.cfg.Sanitizer.Sanitize("couldn't start: " + err.Error())}, nil
	}
	out, _ := h.cfg.outcome(res, hook.Timeout, "", false)
	run := domain.HookRun{
		Status:      domain.HookFailed,
		ExitCode:    out.ExitCode,
		HasExitCode: out.HasExitCode,
		Signal:      res.Signal,
		Truncated:   out.Truncated,
		Output:      out.Content + cleanup,
	}
	switch {
	case res.Cancelled:
		run.Status = domain.HookCancelled
	case res.TimedOut:
		run.Status = domain.HookTimedOut
	case !out.HasExitCode:
		run.Status = domain.HookKilled
	case out.ExitCode == 0:
		run.Status = domain.HookPassed
	}
	return run, nil
}

func encodeHookInput(in domain.HookInput) ([]byte, error) {
	w := hookInput{Event: string(in.Event), SessionID: in.SessionID, Cwd: in.SessionRoot, CallID: in.CallID, Tool: in.Tool, Extension: in.Extension}
	if in.Event != domain.HookTurnEnd {
		w.ToolInput = jsontext.Value(in.ToolInput)
		if in.Extension != "" {
			command, err := json.Marshal(struct {
				Command string `json:"command"`
				Cwd     string `json:"cwd,omitzero"`
				Stdin   string `json:"stdin,omitzero"`
			}{in.Action.Command, in.Action.Dir, in.Action.Input.Hidden})
			if err != nil {
				return nil, fmt.Errorf("encoding the %s hook's input: %w", in.Event, err)
			}
			w.ToolInput = command
		}
		action, err := encodeHookAction(in.Action)
		if err != nil {
			return nil, err
		}
		if action.Path != "" {
			action.RealPath, _ = contain.RealPathOnDisk(absolutePath(in.SessionRoot, action.Path))
		}
		w.Action = action
	}
	data, err := json.Marshal(w)
	if err != nil {
		return nil, fmt.Errorf("encoding the %s hook's input: %w", in.Event, err)
	}
	return append(data, '\n'), nil
}

func absolutePath(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func encodeHookAction(a permission.Action) (*hookAction, error) {
	switch a.Kind {
	case permission.ActionCommand:
		return &hookAction{Kind: "command", Command: a.Command, Background: a.Background}, nil
	case permission.ActionShell:
		return &hookAction{Kind: "shell", Operation: a.Shell.Operation, ID: a.Shell.ID, WaitSeconds: a.Shell.WaitSeconds()}, nil
	case permission.ActionEdit:
		oldText, newText := a.Edit.OldText, a.Edit.NewText
		return &hookAction{Kind: "edit", Path: a.Edit.Path, Location: locationNames[a.Edit.Location], Create: a.Edit.Create, OldText: &oldText, NewText: &newText}, nil
	case permission.ActionSkill:
		return &hookAction{Kind: "skill", Skill: a.Skill.Name, File: a.Skill.File}, nil
	case permission.ActionRead:
		r := a.Read
		return &hookAction{Kind: "read", Path: r.Path, Location: locationNames[r.Location], Offset: r.Offset, Limit: r.Limit}, nil
	case permission.ActionExplore:
		return &hookAction{Kind: "explore", Question: a.Question, Helper: a.Helper, Operation: hookHelperOps[a.HelperOp]}, nil
	case permission.ActionQuestion:
		choices := make([]hookChoice, 0, len(a.Choices.List()))
		for _, c := range a.Choices.List() {
			choices = append(choices, hookChoice{Text: c.Text, Detail: c.Detail})
		}
		return &hookAction{Kind: "question", Question: a.Question, Choices: choices}, nil
	case permission.ActionNotes:
		text := a.Notes
		return &hookAction{Kind: "notes", Text: &text}, nil
	case permission.ActionBuild:
		tasks := make([]hookTask, 0, len(a.Handoff.List()))
		for _, t := range a.Handoff.List() {
			tasks = append(tasks, hookTask{ID: t.ID, Task: t.Task, DoneWhen: t.DoneWhen})
		}
		return &hookAction{Kind: "build", Task: a.Task, Tasks: tasks, Fresh: a.Fresh}, nil
	case permission.ActionBuildMessage:
		text := a.Task
		return &hookAction{Kind: "build_message", Text: &text}, nil
	case permission.ActionBuildDiff:
		return &hookAction{Kind: "build_diff", Path: a.DiffPath}, nil
	case permission.ActionBuildReport:
		return &hookAction{Kind: "build_report"}, nil
	case permission.ActionSearch:
		return &hookAction{Kind: "search", Path: a.Read.Path, Location: locationNames[a.Read.Location], Pattern: a.Search.Pattern, Name: a.Search.Name}, nil
	case permission.ActionMCP:
		return &hookAction{Kind: "mcp", Server: a.MCP.Server, Name: a.MCP.Tool, Args: a.MCP.Arguments}, nil
	case permission.ActionExtension:
		return &hookAction{Kind: "extension", Server: a.Extension.Entry, Name: a.Extension.Tool, Args: a.Extension.Input}, nil
	case permission.ActionToolbox:
		t := a.Toolbox
		return &hookAction{Kind: "toolbox", Operation: t.Operation, Query: t.Query, Server: t.Group, Name: t.Tool, Page: t.Page}, nil
	}
	return nil, fmt.Errorf("encoding a hook's input: the %s call's action has an unknown kind %d", a.Tool, a.Kind)
}

var hookHelperOps = map[permission.HelperOp]string{
	permission.HelperFollowUp: "follow_up",
	permission.HelperClose:    "close",
}
