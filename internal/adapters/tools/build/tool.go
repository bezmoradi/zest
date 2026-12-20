package build

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	maxTaskRunes  = 16000
	maxDiffBytes  = 256 << 10
	diffSchema    = `{"type":"object","properties":{"path":{"type":"string"}},"additionalProperties":false}`
	diffAbout     = "Shows the unified diff of every change made to the project's files since this prompt's first change, which includes all of the builder's work in this prompt. " +
		"Give path, relative to the project, to see one file or folder. It only reads, and an empty result means nothing changed."
)

var (
	buildSchema = `{"type":"object","properties":{"task":{"type":"string","maxLength":` + strconv.Itoa(maxTaskRunes) + `}},"required":["task"],"additionalProperties":false}`
	buildAbout  = "Hands a task to the builder, the only one in this session that edits files and runs commands, command tools, MCP tools and background shells, and returns its report when it is done. " +
		"The builder keeps one conversation for the whole session, so a later task can build on an earlier one; it gets the project's instruction files and skills, keeps its own notes, and asks for approval as the session's rules say. " +
		"Write the task so it stands on its own, in at most " + strconv.Itoa(maxTaskRunes) + " characters: the goal, the files that matter, the rules to follow and the checks to run. Builds run one at a time, in order. " +
		"The user can steer the builder while it works; what they said comes back with the report."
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
	Task *string `json:"task"`
}

type diffInput struct {
	Path *string `json:"path"`
}

func New(sanitizer contracts.Sanitizer) (*Tool, *DiffTool, error) {
	if sanitizer == nil {
		return nil, nil, errors.New("build tools: no sanitizer")
	}
	return &Tool{sanitizer: sanitizer}, &DiffTool{sanitizer: sanitizer}, nil
}

func (t *Tool) Name() string {
	return domain.BuildTool
}

func (t *Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: domain.BuildTool, Description: buildAbout, InputSchema: []byte(buildSchema), Role: conversation.RoleOrchestrating}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > maxInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(raw), maxInputBytes)
	}
	var in buildInput
	if err := toolinput.Decode(raw, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	switch {
	case in.Task == nil:
		return domain.PreparedCall{}, errors.New(`"task" is missing or null`)
	case strings.TrimSpace(*in.Task) == "":
		return domain.PreparedCall{}, errors.New(`"task" is empty`)
	case strings.ContainsRune(*in.Task, 0):
		return domain.PreparedCall{}, errors.New(`"task" contains a NUL character`)
	case len([]rune(*in.Task)) > maxTaskRunes:
		return domain.PreparedCall{}, fmt.Errorf(`"task" is longer than %d characters`, maxTaskRunes)
	}
	action := permission.Action{Kind: permission.ActionBuild, Tool: domain.BuildTool, Task: *in.Task}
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
	summary := t.sanitizer.Sanitize(result.Summary())
	text := t.sanitizer.Sanitize(result.Text())
	if result.End.Reason == domain.EndCancelled {
		return domain.Outcome{Status: domain.StatusCancelled, Content: text, IsError: true, Summary: summary}, nil
	}
	return domain.Outcome{Status: domain.StatusCompleted, Content: text, IsError: result.Failed(), Summary: summary}, nil
}

func (t *DiffTool) Name() string {
	return domain.BuildDiffTool
}

func (t *DiffTool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: domain.BuildDiffTool, Description: diffAbout, InputSchema: []byte(diffSchema), ReadOnly: true, Role: conversation.RoleOrchestrating}
}

func (t *DiffTool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > maxInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(raw), maxInputBytes)
	}
	var in diffInput
	if err := toolinput.Decode(raw, &in); err != nil {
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
	summary := fmt.Sprintf("%d %s changed", files, plural(files, "file", "files"))
	return domain.Outcome{Status: domain.StatusCompleted, Content: t.sanitizer.Sanitize(diff) + cut, Summary: summary}, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
