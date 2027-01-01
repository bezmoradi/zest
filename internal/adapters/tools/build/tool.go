package build

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxInputBytes = 64 << 10
	maxDiffBytes  = 256 << 10
	diffSchema    = `{"type":"object","properties":{"path":{"type":"string"}},"additionalProperties":false}`
	diffAbout     = "Refused unless builder mode is on. In builder mode, shows the unified diff of every change made to the project's files since this prompt's first change, which includes all of the builder's work in this prompt. " +
		"Give path, relative to the project, to see one file or folder. It only reads. When nothing changed it answers no changes in this prompt."
)

var (
	taskID      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	buildSchema = `{"type":"object","properties":{` +
		`"task":{"type":"string","maxLength":` + strconv.Itoa(domain.MaxHandoffRunes) + `,"description":"What the whole handoff is for: the goal, the files that matter, the rules to follow and the checks to run."},` +
		`"tasks":{"type":"array","minItems":1,"maxItems":` + strconv.Itoa(domain.MaxBuildTasks) + `,"description":"The numbered tasks; the builder reports on each ID.","items":{"type":"object","properties":{` +
		`"id":{"type":"string","pattern":"^[A-Za-z0-9][A-Za-z0-9._-]*$","maxLength":` + strconv.Itoa(domain.MaxBuildTaskIDRunes) + `,"description":"A short ID unique in this build, such as 1 or H2."},` +
		`"task":{"type":"string","description":"This task on its own."},` +
		`"done_when":{"type":"string","description":"What shows this task is done, such as a check that passes."}},` +
		`"required":["id","task","done_when"],"additionalProperties":false}},` +
		`"fresh":{"type":"boolean","description":"true starts a new builder with a new conversation for this build; leave it out to keep the builder's conversation."}},` +
		`"required":["task","tasks"],"additionalProperties":false}`
	buildAbout = "Refused unless builder mode is on. It is off until a block at the start of a message says it is on; while it is off, make every change and run every check yourself with edit and bash. In builder mode, hands work to the builder, the only one that then edits files and runs commands, command tools, MCP tools and background shells, and returns its report when it is done: as its result or, when the result says started, by itself in a later message. When it says started, tell the user what you started and end your turn; don't wait for the report or ask for it. " +
		"Give task, what the whole handoff is for, and tasks, the numbered tasks, each with an id, the task and done_when, what shows it is done. " +
		"The builder ends with a report that gives every task ID a status, done, not_done or blocked, with its evidence, and lists its decisions, the problems it found and any changes outside the tasks. " +
		"The builder keeps one conversation for the whole session, so a later build can build on an earlier one; set fresh to true to start a new builder instead, which gets the earlier builder's notes but not its conversation. " +
		"It gets the project's instruction files and skills, keeps its own notes, and asks for approval as the session's rules say. " +
		"Write the handoff so it stands on its own, in at most " + strconv.Itoa(domain.MaxHandoffRunes) + " characters in all. Builds run one at a time, in order. " +
		"While the builder works after started, you answer the user, read and search, and pass on what changes its task with build_message."
)

type Tool struct {
	sanitizer contracts.Sanitizer
}

type DiffTool struct {
	sanitizer contracts.Sanitizer
}

var (
	_ ports.Tool = (*Tool)(nil)
	_ ports.Tool = (*DiffTool)(nil)
)

type buildInput struct {
	Task  *string      `json:"task"`
	Tasks *[]taskInput `json:"tasks"`
	Fresh *bool        `json:"fresh"`
}

type taskInput struct {
	ID       *string `json:"id"`
	Task     *string `json:"task"`
	DoneWhen *string `json:"done_when"`
}

type diffInput struct {
	Path *string `json:"path"`
}

func New(sanitizer contracts.Sanitizer) (*Tool, *DiffTool, *MessageTool, error) {
	if sanitizer == nil {
		return nil, nil, nil, errors.New("build tools: no sanitizer")
	}
	return &Tool{sanitizer: sanitizer}, &DiffTool{sanitizer: sanitizer}, &MessageTool{sanitizer: sanitizer}, nil
}

func (t *Tool) Name() string {
	return domain.BuildTool
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: domain.BuildTool, Description: buildAbout, InputSchema: []byte(buildSchema), Role: conversation.RoleOrchestrating}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in buildInput
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if err := text("task", in.Task); err != nil {
		return domain.PreparedCall{}, err
	}
	if len([]rune(*in.Task)) > domain.MaxHandoffRunes {
		return domain.PreparedCall{}, fmt.Errorf(`"task" is longer than %d characters`, domain.MaxHandoffRunes)
	}
	tasks, err := buildTasks(in.Tasks)
	if err != nil {
		return domain.PreparedCall{}, err
	}
	size := len([]rune(*in.Task))
	for _, t := range tasks {
		size += len([]rune(t.ID)) + len([]rune(t.Task)) + len([]rune(t.DoneWhen))
	}
	if size > domain.MaxHandoffRunes {
		return domain.PreparedCall{}, fmt.Errorf("the task and the tasks are longer than %d characters in all", domain.MaxHandoffRunes)
	}
	action := permission.Action{Kind: permission.ActionBuild, Tool: domain.BuildTool, Task: *in.Task, Handoff: &permission.Handoff{Tasks: tasks}, Fresh: in.Fresh != nil && *in.Fresh}
	return domain.PreparedCall{CallID: callID, Tool: domain.BuildTool, Action: action}, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionBuild {
		return domain.Outcome{}, fmt.Errorf("build tool: call %s is not a build call", call.CallID)
	}
	if hooks.Build == nil {
		return domain.Outcome{}, fmt.Errorf("build tool: call %s has no builder to run", call.CallID)
	}
	result := hooks.Build(ctx, call.CallID, call.Action)
	if result.Started {
		return domain.Outcome{Status: domain.StatusCompleted, Content: result.Text(), Summary: result.Summary(), Started: true}, nil
	}
	summary := t.sanitizer.Sanitize(result.Summary())
	text := t.sanitizer.Sanitize(result.Text())
	report := result.Handoff
	if result.End.Reason == domain.EndCancelled {
		return domain.Outcome{Status: domain.StatusCancelled, Content: text, IsError: true, Summary: summary, Report: &report}, nil
	}
	return domain.Outcome{Status: domain.StatusCompleted, Content: text, IsError: result.Failed(), Summary: summary, Report: &report}, nil
}

func text(name string, v *string) error {
	switch {
	case v == nil:
		return fmt.Errorf("%q is missing or null", name)
	case strings.TrimSpace(*v) == "":
		return fmt.Errorf("%q is empty", name)
	case strings.ContainsRune(*v, 0):
		return fmt.Errorf("%q contains a NUL character", name)
	}
	return nil
}

func buildTasks(in *[]taskInput) ([]permission.BuildTask, error) {
	switch {
	case in == nil:
		return nil, errors.New(`"tasks" is missing or null`)
	case len(*in) == 0:
		return nil, errors.New(`"tasks" is empty; give at least one task`)
	case len(*in) > domain.MaxBuildTasks:
		return nil, fmt.Errorf(`"tasks" holds %d tasks, over the limit of %d`, len(*in), domain.MaxBuildTasks)
	}
	seen := make(map[string]bool, len(*in))
	out := make([]permission.BuildTask, 0, len(*in))
	for i, t := range *in {
		at := fmt.Sprintf("tasks[%d].", i)
		for _, f := range []struct {
			name string
			v    *string
		}{{"id", t.ID}, {"task", t.Task}, {"done_when", t.DoneWhen}} {
			if err := text(at+f.name, f.v); err != nil {
				return nil, err
			}
		}
		id := *t.ID
		switch {
		case len([]rune(id)) > domain.MaxBuildTaskIDRunes:
			return nil, fmt.Errorf("%q is longer than %d characters", at+"id", domain.MaxBuildTaskIDRunes)
		case !taskID.MatchString(id):
			return nil, fmt.Errorf("%q is %q; an ID starts with a letter or digit and holds only letters, digits, '.', '_' and '-'", at+"id", id)
		case seen[id]:
			return nil, fmt.Errorf("%q repeats the ID %q; each task needs its own", at+"id", id)
		}
		seen[id] = true
		out = append(out, permission.BuildTask{ID: id, Task: *t.Task, DoneWhen: *t.DoneWhen})
	}
	return out, nil
}

func (t *DiffTool) Name() string {
	return domain.BuildDiffTool
}

func (t *DiffTool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: domain.BuildDiffTool, Description: diffAbout, InputSchema: []byte(diffSchema), ReadOnly: true, Role: conversation.RoleOrchestrating}
}

func (t *DiffTool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in diffInput
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	path := ""
	if in.Path != nil {
		p, err := projectPath(*in.Path)
		if err != nil {
			return domain.PreparedCall{}, err
		}
		path = p
	}
	action := permission.Action{Kind: permission.ActionBuildDiff, Tool: domain.BuildDiffTool, DiffPath: path}
	return domain.PreparedCall{CallID: callID, Tool: domain.BuildDiffTool, Action: action}, nil
}

func projectPath(raw string) (string, error) {
	switch {
	case strings.TrimSpace(raw) == "":
		return "", errors.New(`"path" is empty; leave it out to see every change`)
	case strings.ContainsRune(raw, 0):
		return "", errors.New(`"path" contains a NUL character`)
	case filepath.IsAbs(raw):
		return "", errors.New(`"path" must be relative to the project`)
	}
	if err := toolinput.CheckPath(raw); err != nil {
		return "", err
	}
	clean := filepath.ToSlash(filepath.Clean(raw))
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, ":") {
		return "", errors.New(`"path" must name a file or folder inside the project`)
	}
	if clean == "." {
		return "", nil
	}
	return clean, nil
}

func (t *DiffTool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionBuildDiff {
		return domain.Outcome{}, fmt.Errorf("build_diff tool: call %s is not a build_diff call", call.CallID)
	}
	if hooks.BuildDiff == nil {
		return domain.Outcome{}, fmt.Errorf("build_diff tool: call %s has no snapshots to read", call.CallID)
	}
	diff, err := hooks.BuildDiff(ctx, call.Action.DiffPath)
	if err != nil {
		text := t.sanitizer.Sanitize("build_diff failed: " + err.Error())
		return domain.Outcome{Status: domain.StatusFailed, Content: text, IsError: true, Summary: text}, nil
	}
	if diff == "" {
		return domain.Outcome{Status: domain.StatusCompleted, Content: "no changes in this prompt", Summary: "no changes"}, nil
	}
	cut := ""
	if len(diff) > maxDiffBytes {
		diff, cut = diff[:maxDiffBytes], fmt.Sprintf("\n[the diff is longer than %d KiB and was cut here; give path to see one file]", maxDiffBytes>>10)
	}
	files := strings.Count(diff, "\ndiff --git ") + boolInt(strings.HasPrefix(diff, "diff --git "))
	summary := fmt.Sprintf("%d %s changed", files, domain.Plural(files, "file", "files"))
	return domain.Outcome{Status: domain.StatusCompleted, Content: t.sanitizer.Sanitize(diff) + cut, Summary: summary}, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
