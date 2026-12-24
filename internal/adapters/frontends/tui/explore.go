package tui

import (
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const glyphExplore = "◎"

type exploreStart struct {
	at       time.Time
	cost     int64
	costless bool
	build    bool
}

func (m *model) commitExploreCall(callID string, a permission.Action) {
	m.explores[callID] = exploreStart{costless: a.HelperOp == permission.HelperClose}
	m.commitExact(func(add addLine) {
		text := a.HelperLabel()
		if a.HelperOp != permission.HelperClose {
			text += " " + m.reveal(a.Question)
		}
		add(span{glyphExplore + " ", m.th.command.Bold(true)}, text, m.th.command)
	})
}

func (m *model) takeExploreResult(callID string, o agentdomain.Outcome) bool {
	start, ok := m.explores[callID]
	if !ok {
		return false
	}
	delete(m.explores, callID)
	lead := span{"  " + glyphResult + " ", m.th.muted}
	if start.build {
		lead = span{glyphBuild + " ", m.th.command}
	}
	took := separator + agentdomain.FormatElapsed(o.Took) + separator + agentdomain.FormatRoundedDollars(o.CostMicroUSD)
	if start.build {
		took = separator + elapsedSince(start.at) + separator + agentdomain.FormatRoundedDollars(m.usage.CostMicroUSD-start.cost)
	}
	if start.costless {
		took = ""
	}
	switch {
	case o.Status == agentdomain.StatusCompleted && !o.IsError:
		m.commitWrapped(lead, m.sanitize(o.Summary)+took, m.th.success)
	case o.Status == agentdomain.StatusNotRun:
		m.commitResult(o)
	case start.build && o.Summary != "":
		m.commitWrapped(lead, m.sanitize(o.Summary)+took, m.th.danger)
	default:
		reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		m.commitWrapped(lead, reason+took, m.th.danger)
	}
	if start.build {
		m.commitBuildReport(o.Report)
	}
	return true
}
