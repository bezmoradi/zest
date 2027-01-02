package tui

import (
	"strings"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type exploreStart struct {
	at       time.Time
	cost     conversation.Spent
	costless bool
	build    bool

	correction bool
}

func (m *model) commitExploreCall(callID string, a permission.Action) {
	m.explores[callID] = exploreStart{costless: a.HelperOp == permission.HelperClose}
	text := a.HelperLabel()
	if a.HelperOp != permission.HelperClose {
		text += " " + m.reveal(a.Question)
	}
	m.commitExactCall(helperCall, text)
}

func (m *model) takeExploreResult(callID string, o agentdomain.Outcome) bool {
	start, ok := m.explores[callID]
	if !ok {
		return false
	}
	delete(m.explores, callID)
	say := m.commitOutcome
	if start.build {
		say = func(text string, how kind) { m.commitCall(buildCall, text, how) }
	}
	if o.Started {
		m.commitNote(m.sanitize(o.Summary), asDetail)
		return true
	}
	if start.correction && o.Summary == agentdomain.CorrectionWaiting {
		return true
	}
	took := separator + agentdomain.FormatElapsed(o.Took) + agentdomain.CostAfter(separator, o.Cost)
	if start.build {
		took = separator + elapsedSince(start.at) + agentdomain.CostAfter(separator, m.spent.Since(start.cost))
	}
	if start.costless {
		took = ""
	}
	switch {
	case o.Status == agentdomain.StatusCompleted && !o.IsError:
		say(m.sanitize(o.Summary)+took, asDone)
	case o.Status == agentdomain.StatusNotRun:
		m.commitResult(o)
	case start.build && o.Summary != "":
		say(m.sanitize(o.Summary)+took, asError)
	default:
		reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		say(reason+took, asError)
	}
	if start.build {
		m.commitBuildReport(o.Report)
	}
	return true
}
