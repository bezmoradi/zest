package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/instructions/skills"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/skill"
	"github.com/bezmoradi/zest/internal/adapters/tools/toolbox"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const agentColumnGap = 2

func newAgentsCommand(stdout, stderr io.Writer, exitCode *int, load configLoader) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agents",
		Short: "List the agents /agent can run",
		Args:  subcommandArgs("zest agents takes list"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List your agents and this project's",
		Long:  "zest agents list lists the agents in ~/.agents/agents and in the project's\n.agents/agents, as /agent does in a session. Run one with\nzest --print \"/agent <name> <task>\".",
		Args:  exactArgs(0, "zest agents list takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listAgents(cmd.Context(), stdout, stderr, exitCode, load)
		},
	})
	return cmd
}

func listAgents(ctx context.Context, stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	failed := func(err error) error {
		if err != nil {
			*exitCode = agentdomain.ExitError
		}
		return err
	}
	root, err := sessionRoot()
	if err != nil {
		return failed(err)
	}
	sanitizer, home := newSanitizer(), homeFolder()
	found := findAgents(ctx, root, newInstructionRules(cfg.Paths))
	agents := agentList(found)
	for _, notice := range agents.Notices {
		if err := printNotice(stderr, sanitizer.Sanitize(notice)); err != nil {
			return failed(err)
		}
	}
	if len(agents.Entries) == 0 {
		agents.UserFolder = permission.Tilde(agents.UserFolder, home)
		agents.ProjectFolder = permission.Tilde(agents.ProjectFolder, home)
		_, err := fmt.Fprintf(stdout, "No agents found: %s.\n", sanitizer.Reveal(agents.WhereToPut()))
		return failed(err)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, agentColumnGap, ' ', 0)
	if _, err := fmt.Fprintln(w, "NAME\tWHOSE\tDESCRIPTION"); err != nil {
		return failed(err)
	}
	for _, e := range agents.Entries {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", sanitizer.Reveal(e.Name), e.Whose(), sanitizer.RevealLine(e.Description)); err != nil {
			return failed(err)
		}
	}
	return failed(w.Flush())
}

func findAgents(ctx context.Context, root string, rules instructionRules) instructions.Agents {
	home, project, notices := instructionFolders(ctx, root, "agents")
	found := instructions.FindAgents(ctx, skills.New(skill.KeysToHide(nil, ansi.NextInEscape)), rules, home, project)
	found.Notices = append(notices, found.Notices...)
	return found
}

func agentList(found instructions.Agents) agentdomain.Agents {
	out := agentdomain.Agents{Notices: found.Notices, UserFolder: found.UserFolder, ProjectFolder: found.ProjectFolder}
	for _, a := range found.List {
		out.Entries = append(out.Entries, agentdomain.AgentEntry{Name: a.Name, Scope: a.Scope.String(), File: a.Found, Description: a.Description, Shadows: a.Shadows})
	}
	return out
}

func withAgents(ctx context.Context, ws agentports.Workspace, root string, paths configs.Paths, secrets func() []string, sink agentports.EventSink) (agentports.Workspace, error) {
	found := findAgents(ctx, root, newInstructionRules(paths))
	if err := emitNotices(sink, found.Notices); err != nil {
		return ws, err
	}
	ws.Agents = agentList(found)
	ws.AgentFiles = agentFiles{found: found, src: skills.New(skill.KeysToHide(secrets, ansi.NextInEscape))}
	ws.AgentTools = ws.ReviewTools
	if box, ok := ws.Tools.Lookup(toolbox.Name); ok {
		ws.AgentTools = tools.NewView(ws.ReviewTools, nil, box)
	}
	return ws, nil
}

type agentFiles struct {
	found instructions.Agents
	src   skills.Source
}

var _ agentports.AgentFiles = agentFiles{}

func (f agentFiles) Load(ctx context.Context, name string) (agentdomain.AgentFile, error) {
	text, err := f.found.Load(ctx, f.src, name)
	if err != nil {
		return agentdomain.AgentFile{}, err
	}
	return agentdomain.AgentFile{Scope: text.Agent.Scope.String(), Path: text.Agent.Found, Instructions: text.Body, Unused: text.Unused}, nil
}

func agentAsked(prompt string, images int, clean bool) (bool, error) {
	switch {
	case slashWord(prompt) != agentdomain.AgentCommand:
		return false, nil
	case images > 0:
		return true, usageError{"/agent takes no images"}
	case clean:
		return true, usageError{agentdomain.AgentsOff}
	}
	return true, nil
}

func agentInput(prompt string) string {
	return strings.TrimPrefix(strings.TrimSpace(prompt), "/"+agentdomain.AgentCommand)
}
