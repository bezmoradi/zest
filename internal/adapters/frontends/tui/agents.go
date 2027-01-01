package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	agentLabel  = "running an agent"
	agentPrefix = "/" + agentdomain.AgentCommand + " "
)

type agentDoneMsg struct {
	end agentdomain.PanelEnd
	use string
}

func (m *model) agentCommand(input string) tea.Cmd {
	if m.cfg.Clean {
		m.commitNote(agentdomain.AgentsOff, asDetail)
		return nil
	}
	if strings.TrimSpace(input) == "" {
		m.commitAgents()
		return nil
	}
	req, err := m.session.Agents.Request(input, agentdomain.AgentListHere)
	if err != nil {
		m.commitError(m.errorText(err))
		return nil
	}
	runner := m.session.AgentRunner
	m.review = &agentdomain.PanelProgress{Agent: req.Name, Started: time.Now()}
	use := m.takeUse()
	return m.startWork(agentLabel, func(ctx context.Context) tea.Msg {
		return agentDoneMsg{end: runner.RunAgent(ctx, req), use: use}
	})
}

func (m *model) onAgentDone(msg agentDoneMsg) tea.Cmd {
	return m.onPanelDone(msg.end, msg.use, m.commitAnswer)
}

func (m *model) commitAnswer(p *agentdomain.PanelProgress, end agentdomain.RunEnd) {
	switch p.Outcome {
	case agentdomain.PanelFinished:
		if end.Reason == agentdomain.EndFinished {
			m.commitDone([]cell{{m.sanitize(p.Summary), asValue}})
		} else {
			m.commitWarning(m.sanitize(p.Summary))
		}
		m.commitAssistant(m.prose(p.Report), "", 0)
	case agentdomain.PanelStopped, agentdomain.PanelAtLimit:
		m.commitWarning(m.sanitize(p.Summary))
	default:
		m.commitEnd(end)
		m.resume = ""
	}
}

func (m *model) commitAgents() {
	agents := m.session.Agents
	userFolder := shortPath(m.reveal(agents.UserFolder), m.home)
	projectFolder := shortPath(m.reveal(agents.ProjectFolder), m.home)
	shorten := foldersShortened(agents.UserFolder, agents.ProjectFolder, instructions.AgentsFolder(""), m.home)
	warnings := warningRows(m.shortened(agents.Notices, shorten))
	if len(agents.Entries) == 0 {
		var where []screen.Record
		if agents.UserFolder != "" {
			where = append(where, exactRow("Yours", userFolder))
		}
		if agents.ProjectFolder != "" {
			where = append(where, exactRow("This project's", projectFolder))
		}
		m.showReport(screen.Report{
			Groups:  []screen.ReportGroup{{Records: where}, {Records: warnings}},
			Closing: "No agents found: put a Markdown file with a name and a description in one of these, and `/reload` or the next new session finds it",
		})
		return
	}
	does := actions{}
	var groups []screen.ReportGroup
	for _, scope := range []struct{ name, title, folder string }{
		{instructions.ScopeUser.String(), "Yours", userFolder},
		{instructions.ScopeProject.String(), "This project's", projectFolder},
	} {
		group := screen.ReportGroup{Title: scope.title, Note: scope.folder}
		for _, e := range agents.Entries {
			if e.Scope == scope.name {
				group.Records = append(group.Records, screen.Record{Name: m.reveal(e.Name), Text: []screen.Value{exactly(screen.Muted, m.sanitize(e.Description))}})
			}
		}
		group.Records = m.startable(does, group.Records, m.agentItems())
		groups = append(groups, group)
	}
	m.showStartable(does, screen.Report{Groups: append(groups, screen.ReportGroup{Records: warnings}), Closing: "Start one with " + agentdomain.AgentUsage})
}

func (m *model) agentItems() []slashCommand {
	var items []slashCommand
	for _, e := range m.session.Agents.Entries {
		name := agentPrefix + m.typable(e.Name)
		items = append(items, slashCommand{key: name + " <task>", about: m.sanitize(e.Description), fill: name, agent: true})
	}
	return items
}

func (m *model) agentsNamed(typed string) []slashCommand {
	var items []slashCommand
	for _, c := range m.agentItems() {
		if c.matches(typed) {
			items = append(items, c)
		}
	}
	if len(items) == 1 && items[0].name() == typed {
		return nil
	}
	return items
}
