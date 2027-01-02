package main

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	"github.com/bezmoradi/zest/internal/adapters/instructions/skills"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/tools/skill"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

func instructionFolders(ctx context.Context, root, what string) (home, project string, notices []string) {
	project, err := agentsmd.New().ProjectRoot(ctx, root)
	if err != nil {
		notices = append(notices, instructions.Notice("looking for project %s only in the session root: %v", what, err))
		project = root
	}
	if home, err = os.UserHomeDir(); err != nil {
		notices = append(notices, instructions.Notice("not looking for your own %s: %v", what, err))
	}
	return home, project, notices
}

func findSkills(ctx context.Context, root string, cfg configs.Config, isolated bool) instructions.Skills {
	home, project, notices := instructionFolders(ctx, root, "skills")
	found := instructions.FindSkills(ctx, skills.New(skill.KeysToHide(nil, ansi.NextInEscape)), newInstructionRules(cfg.Paths), home, project)
	found.Notices = append(notices, found.Notices...)
	return found.With(builtInGuide(cfg.Paths, keysOf(cfg.Keys), isolated))
}

func addSkills(registry agentports.ToolRegistry, found instructions.Skills, active []agentdomain.ActiveExtension, paths configs.Paths, secrets func() []string, sanitizer contracts.Sanitizer, sink agentports.EventSink) (agentdomain.Skills, agentports.SkillCommands, error) {
	out := skillList(found, active)
	for _, notice := range skillNotices(out) {
		if err := sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: notice}); err != nil {
			return agentdomain.Skills{}, nil, fmt.Errorf("writing output: %w", err)
		}
	}
	src := skills.New(skill.KeysToHide(secrets, ansi.NextInEscape))
	commands := skillCommands{found: found, src: src, paths: paths}
	names := found.Names()
	if len(names) == 0 {
		return out, commands, nil
	}
	var builtIn skill.BuiltIn
	if guide, ok := found.BuiltIn(); ok {
		builtIn = skill.BuiltIn{Name: guide.Name, Description: guide.Description}
	}
	tool, err := skill.New(skill.Config{
		Names:   names,
		BuiltIn: builtIn,
		Load: func(ctx context.Context, name, file string) (string, error) {
			return found.Load(ctx, src, name, file)
		},
		Sanitizer: sanitizer,
	})
	if err != nil {
		return agentdomain.Skills{}, nil, err
	}
	if err := registry.Register(tool); err != nil {
		return agentdomain.Skills{}, nil, err
	}
	return out, commands, nil
}

func nameOwner(active []agentdomain.ActiveExtension, name string) string {
	if tui.BuiltIn(name) {
		return agentdomain.ZestsCommand
	}
	if extension := agentdomain.CommandOwner(active, name); extension != "" {
		return agentdomain.CommandOf(extension)
	}
	return ""
}

func skillList(found instructions.Skills, active []agentdomain.ActiveExtension) agentdomain.Skills {
	out := agentdomain.Skills{List: markedList(found), Notices: found.Notices, UserFolder: found.UserFolder, ProjectFolder: found.ProjectFolder, LongestName: instructions.LongestSkillName}
	for _, s := range found.List {
		owner := nameOwner(active, s.Name)
		out.Entries = append(out.Entries, agentdomain.SkillEntry{
			Name:        s.Name,
			Scope:       s.Scope.String(),
			Folder:      s.Found,
			Description: s.Description,
			CommandOnly: s.CommandOnly,
			Shadows:     s.Shadows,
			Command:     s.Typable() && owner == "",
			NameOwner:   owner,
		})
	}
	return out
}

func markedList(found instructions.Skills) string {
	found.List = slices.Clone(found.List)
	for i, s := range found.List {
		s.Folder, s.Description = conversation.MarkTags(s.Folder), conversation.MarkTags(s.Description)
		found.List[i] = s
	}
	return found.Block()
}

func skillNotices(found agentdomain.Skills) []string {
	return slices.Concat(found.Notices, found.Clashes())
}

type skillCommands struct {
	found instructions.Skills
	src   skills.Source
	paths configs.Paths
}

var _ agentports.SkillCommands = skillCommands{}

func (c skillCommands) Expand(ctx context.Context, name, arguments string) (string, error) {
	text, err := c.found.Command(ctx, c.src, name, arguments)
	if err != nil {
		return "", err
	}
	if guide, ok := c.found.BuiltIn(); ok && name == guide.Name {
		if err := leaveStamp(c.paths, guideStartedStamp); err != nil {
			return "", err
		}
	}
	return conversation.MarkSkill(text), nil
}
