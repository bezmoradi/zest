package skill

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	Name          = conversation.SkillTool
	maxInputBytes = 64 << 10
	schemaFormat  = `{"type":"object","properties":{"name":{"type":"string","enum":%s},"file":{"type":"string"}},"required":["name"],"additionalProperties":false}`
	description   = "Loads an installed skill, a folder of instructions, and sometimes scripts and other files, for a particular task; `name` is the skill's name. " +
		"With only `name`, it returns the skill's SKILL.md instructions, the skill's folder and the names of the other files in it. " +
		"With `file`, a path relative to the skill's folder such as `references/guide.md`, it returns that file. " +
		"It only reads files inside the skill's folder, so it runs without asking; run a skill's scripts with bash, if you can use it; it asks as usual. " +
		"Files over 64 KiB are cut."
	builtInFormat = " The skill `%s` is built into Zest and isn't in the list of installed skills; its files are Zest's own documents, which it lists, and `file` also takes one section of a document, such as `reference/commands.md#undo`: %s"
)

type Config struct {
	Names     []string
	BuiltIn   BuiltIn
	Load      func(ctx context.Context, skill, file string) (string, error)
	Sanitizer contracts.Sanitizer
}

type BuiltIn struct {
	Name        string
	Description string
}

type Tool struct {
	cfg    Config
	schema []byte
}

var _ ports.Tool = (*Tool)(nil)

type input struct {
	Name *string `json:"name"`
	File *string `json:"file"`
}

func New(cfg Config) (*Tool, error) {
	if len(cfg.Names) == 0 || cfg.Load == nil || cfg.Sanitizer == nil {
		return nil, errors.New("skill tool: names, loader or sanitizer not configured")
	}
	names, err := json.Marshal(cfg.Names)
	if err != nil {
		return nil, fmt.Errorf("skill tool: encoding the skill names: %w", err)
	}
	return &Tool{cfg: cfg, schema: fmt.Appendf(nil, schemaFormat, names)}, nil
}

func (t *Tool) Name() string {
	return Name
}

func (t *Tool) Spec() conversation.ToolSpec {
	about := description
	if t.cfg.BuiltIn.Name != "" {
		about += fmt.Sprintf(builtInFormat, t.cfg.BuiltIn.Name, t.cfg.BuiltIn.Description)
	}
	return conversation.ToolSpec{
		ReadOnly:    true,
		Role:        conversation.RolePlanning,
		Name:        Name,
		Description: about,
		InputSchema: t.schema,
	}
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in input
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Name == nil {
		return domain.PreparedCall{}, errors.New(`"name" is missing or null`)
	}
	if !slices.Contains(t.cfg.Names, *in.Name) {
		return domain.PreparedCall{}, fmt.Errorf("no skill named %q is installed; the skills are %s", *in.Name, strings.Join(t.cfg.Names, ", "))
	}
	read := permission.SkillRead{Name: *in.Name}
	if in.File != nil {
		read.File = *in.File
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   Name,
		Action: permission.Action{Kind: permission.ActionSkill, Tool: Name, Skill: read},
	}, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionSkill || call.Action.Tool != Name {
		return domain.Outcome{}, fmt.Errorf("skill tool: call %s is not a skill load", call.CallID)
	}
	text, err := t.cfg.Load(ctx, call.Action.Skill.Name, call.Action.Skill.File)
	switch {
	case err != nil && ctx.Err() != nil:
		return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled while the skill was read", IsError: true}, nil
	case err != nil:
		return domain.Outcome{
			Status:  domain.StatusFailed,
			Content: t.cfg.Sanitizer.Sanitize("skill " + call.Action.Skill.Name + ": " + err.Error()),
			Summary: t.cfg.Sanitizer.Sanitize(err.Error()),
			IsError: true,
		}, nil
	}
	out := domain.Outcome{Status: domain.StatusCompleted, Content: t.cfg.Sanitizer.Sanitize(text)}
	if hooks.Capture > 0 {
		out.Raw = &domain.RawResult{
			Source:         domain.SourceSkill,
			MaxOutputBytes: domain.FilterOutputCap,
			Skill:          &domain.RawSkill{Skill: call.Action.Skill.Name, File: call.Action.Skill.File, Text: domain.WholeStream(text)},
		}
	}
	return out, nil
}
