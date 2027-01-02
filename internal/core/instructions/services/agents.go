package services

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

type Agents struct {
	List          []domain.Agent
	Notices       []string
	UserFolder    string
	ProjectFolder string
	rules         ports.FileRules
}

func FindAgents(ctx context.Context, src ports.AgentSource, rules ports.FileRules, home, project string) Agents {
	out := Agents{rules: rules}
	var user, proj []domain.Agent
	if home != "" {
		out.UserFolder = domain.AgentsFolder(home)
		user = out.scan(ctx, src, domain.ScopeUser, out.UserFolder, "")
	}
	out.ProjectFolder = domain.AgentsFolder(project)
	if onePlace(src, home, project, domain.AgentsFolder) {
		out.ProjectFolder = out.UserFolder
	} else {
		proj = out.scan(ctx, src, domain.ScopeProject, out.ProjectFolder, project)
	}
	list, _, notices := merge(agentKind, user, proj)
	out.List = list
	out.Notices = append(out.Notices, notices...)
	return out
}

func (a *Agents) scan(ctx context.Context, src ports.AgentSource, scope domain.SkillScope, dir, confineTo string) []domain.Agent {
	found, err := src.ScanAgents(ctx, dir, confineTo)
	if err != nil {
		a.note("couldn't look for agents in %s: %v", dir, err)
		return nil
	}
	for _, skipped := range found.Skipped {
		a.note("skipped %s: %v", skipped.Path, skipped.Err)
	}
	if found.Stopped {
		a.note("stopped looking for agents in %s after %d files; any further agents there weren't found", dir, domain.MaxAgents)
	}
	var agents []domain.Agent
	for _, f := range found.Files {
		if agent, ok := a.read(ctx, src, scope, f); ok {
			agents = append(agents, agent)
		}
	}
	first, notices := firstOfEach(agentKind, dir, agents)
	a.Notices = append(a.Notices, notices...)
	return first
}

func (a *Agents) read(ctx context.Context, src ports.AgentSource, scope domain.SkillScope, f domain.AgentFile) (domain.Agent, bool) {
	agent := domain.Agent{Scope: scope, Found: f.Found, Real: f.Real}
	skip := func(why string) (domain.Agent, bool) {
		a.note("skipped the agent in %s: %s", f.Found, why)
		return domain.Agent{}, false
	}
	c, err := a.readText(ctx, src, agent)
	if err != nil {
		return skip(err.Error())
	}
	fm, _, err := domain.ParseFrontmatter(string(c.Data))
	if err != nil {
		return skip(err.Error())
	}
	description, cut := domain.ListedDescription(fm.Description)
	switch {
	case fm.Name == "":
		return skip("it has no name")
	case domain.NameProblem(fm.Name) != "":
		return skip(domain.NameProblem(fm.Name) + ", so `/agent` couldn't start it")
	case description == "":
		return skip("it has no description")
	}
	if file := strings.TrimSuffix(filepath.Base(f.Found), domain.AgentFileEnd); fm.Name != file {
		a.note("%s: the agent in %s isn't named %s like its file; loaded anyway", fm.Name, f.Found, file)
	}
	if c.Truncated {
		a.note("%s: %s", fm.Name, tooLarge(f.Found))
	}
	if cut {
		a.note("%s: the agent in %s has a description longer than %d characters, so the list gives only the first %d", fm.Name, f.Found, domain.MaxDescription, domain.MaxDescription)
	}
	agent.Name, agent.Description = fm.Name, description
	return agent, true
}

func (a Agents) Load(ctx context.Context, src ports.AgentSource, name string) (domain.AgentText, error) {
	i := slices.IndexFunc(a.List, func(agent domain.Agent) bool { return agent.Name == name })
	if i < 0 {
		return domain.AgentText{}, fmt.Errorf("no agent is named %s", name)
	}
	agent := a.List[i]
	c, err := a.readText(ctx, src, agent)
	if err != nil {
		return domain.AgentText{}, fmt.Errorf("couldn't read %s: %w", agent.Found, err)
	}
	if c.Truncated {
		return domain.AgentText{}, fmt.Errorf("can't start %s: %s", name, tooLarge(agent.Found))
	}
	fm, body, err := domain.ParseFrontmatter(string(c.Data))
	if err != nil {
		return domain.AgentText{}, fmt.Errorf("couldn't read %s: %w", agent.Found, err)
	}
	if body == "" {
		return domain.AgentText{}, fmt.Errorf("can't start %s: %s has no instructions below its front matter", name, agent.Found)
	}
	return domain.AgentText{Agent: agent, Body: body, Unused: fm.UnusedByAgent()}, nil
}

func (a Agents) readText(ctx context.Context, src ports.AgentSource, agent domain.Agent) (domain.Content, error) {
	c, err := src.Read(ctx, filepath.Dir(agent.Real), filepath.Base(agent.Real), domain.MaxAgentBytes)
	if err != nil {
		return domain.Content{}, err
	}
	return checkedText(a.rules, agent.Scope, c, agent.Found, agent.Real)
}

func tooLarge(path string) string {
	return fmt.Sprintf("%s is over %d KiB, the most an agent's file may hold; make it shorter", path, domain.MaxAgentBytes>>10)
}

func (a *Agents) note(format string, args ...any) {
	a.Notices = append(a.Notices, Notice(format, args...))
}
