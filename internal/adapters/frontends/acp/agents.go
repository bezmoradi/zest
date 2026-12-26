package acp

import (
	"context"
	"strings"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const noAgentsHere = "/agent isn't available here"

func (s *sess) runAgent(ctx context.Context, input string) agentdomain.RunEnd {
	finished := agentdomain.RunEnd{Reason: agentdomain.EndFinished}
	if s.host.AgentRunner == nil {
		s.notice("error", noAgentsHere)
		return finished
	}
	if strings.TrimSpace(input) == "" {
		s.notice("info", s.agentsText())
		return finished
	}
	req, err := s.host.Agents.Request(input, agentdomain.AgentListHere)
	if err != nil {
		s.notice("error", err.Error())
		return finished
	}
	return s.runPanel(func() agentdomain.ReviewEnd { return s.host.AgentRunner.RunAgent(ctx, req) })
}

func (s *sess) agentsText() string {
	agents := s.host.Agents
	if len(agents.Entries) == 0 {
		return "No agents found: " + agents.WhereToPut() + "; the next new session finds it."
	}
	var b strings.Builder
	b.WriteString("The agents of this session, started with " + agentdomain.AgentUsage + ":")
	for _, e := range agents.Entries {
		b.WriteString("\n- " + e.Name + " (" + e.Whose() + "): " + e.Description)
	}
	return b.String()
}
