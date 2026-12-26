package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
)

const (
	agentLabel   = "running an agent"
	noAgentsHere = "/agent isn't available here"
	agentPrefix  = "/" + agentdomain.AgentCommand + " "
)

type agentDoneMsg struct {
	end agentdomain.ReviewEnd
	use string
}

func (m *model) agentCommand(input string) tea.Cmd {
	if m.cfg.Clean {
		m.commitInfo([]span{{agentdomain.AgentsOff, m.th.muted}})
		return nil
	}
	if strings.TrimSpace(input) == "" {
		m.commitAgents()
		return nil
	}
	req, err := m.session.Agents.Request(input, agentdomain.AgentListHere)
	if err != nil {
		m.commitUsage(m.sanitize(err.Error()))
		return nil
	}
	runner := m.session.AgentRunner
	if runner == nil {
		m.commitUsage(noAgentsHere)
		return nil
	}
	m.review = &agentdomain.ReviewProgress{Agent: req.Name, Started: time.Now()}
	use := m.takeUse()
	return m.startWork(agentLabel, func(ctx context.Context) tea.Msg {
		return agentDoneMsg{end: runner.RunAgent(ctx, req), use: use}
	})
}

func (m *model) onAgentDone(msg agentDoneMsg) tea.Cmd {
	return m.onPanelDone(msg.end, msg.use, m.commitAnswer)
}

func (m *model) commitAnswer(p *agentdomain.ReviewProgress, end agentdomain.RunEnd) {
	switch p.Outcome {
	case agentdomain.ReviewFinished:
		if end.Reason == agentdomain.EndFinished {
			m.commitDone([]span{{m.sanitize(p.Summary), m.th.plain}})
		} else {
			m.commitNotice(m.sanitize(p.Summary))
		}
		m.commitAssistant(m.prose(p.Report), "", 0)
	case agentdomain.ReviewStopped, agentdomain.ReviewAtLimit:
		m.commitNotice(m.sanitize(p.Summary))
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
	warnings := m.warningRows(m.shortened(agents.Notices, shorten))
	if len(agents.Entries) == 0 {
		var where []reportRow
		if agents.UserFolder != "" {
			where = append(where, m.skillFolderRow("Yours", userFolder))
		}
		if agents.ProjectFolder != "" {
			where = append(where, m.skillFolderRow("This project's", projectFolder))
		}
		m.commitReport(report{
			heading: "Agents",
			groups:  [][]reportRow{where, warnings},
			closing: "No agents found: put a Markdown file with a name and a description in one of these, and the next new session finds it",
		})
		return
	}
	var groups [][]reportRow
	for _, scope := range []struct{ name, title string }{
		{instructions.ScopeUser.String(), "Yours (" + userFolder + ")"},
		{instructions.ScopeProject.String(), "This project's (" + projectFolder + ")"},
	} {
		group := []reportRow{{value: []span{{scope.title, m.th.muted}}}}
		for _, e := range agents.Entries {
			if e.Scope == scope.name {
				group = append(group, reportRow{cols: []span{{m.reveal(e.Name), m.th.accentRegular}}, value: []span{{m.sanitize(e.Description), m.th.plain}}})
			}
		}
		if len(group) > 1 {
			groups = append(groups, group)
		}
	}
	m.commitReport(report{heading: "Agents", groups: append(groups, warnings), closing: "Start one with " + agentdomain.AgentUsage})
}

func (m *model) agentItems() []slashCommand {
	var items []slashCommand
	for _, e := range m.session.Agents.Entries {
		name := agentPrefix + m.reveal(e.Name)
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
