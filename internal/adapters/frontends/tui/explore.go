package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const glyphExplore = "◎"

type exploreStart struct {
	at   time.Time
	cost int64
}

func (m *model) commitExploreCall(callID, question string) {
	m.explores[callID] = exploreStart{at: time.Now(), cost: m.usage.CostMicroUSD}
	m.commit(func() string {
		var lines []string
		add := func(lead span, text string, style lipgloss.Style) {
			for _, l := range m.exactLines(lead, text, style) {
				lines = append(lines, spans(append([]span{l.lead}, l.parts...)...))
			}
		}
		add(span{glyphExplore + " ", m.th.command.Bold(true)}, "explore "+m.reveal(question), m.th.command)
		return strings.Join(lines, "\n")
	})
}

func (m *model) takeExploreResult(callID string, o agentdomain.Outcome) bool {
	start, ok := m.explores[callID]
	if !ok {
		return false
	}
	delete(m.explores, callID)
	lead := span{"  " + glyphResult + " ", m.th.muted}
	took := fmt.Sprintf("%s%ds%s%s", separator, int(time.Since(start.at)/time.Second), separator, agentdomain.FormatMicroUSD(m.usage.CostMicroUSD-start.cost))
	switch {
	case o.Status == agentdomain.StatusCompleted && !o.IsError:
		m.commitWrapped(lead, "explore "+m.sanitize(o.Summary)+took, m.th.success)
	case o.Status == agentdomain.StatusNotRun:
		m.commitResult(o)
	default:
		reason, _, _ := strings.Cut(m.sanitize(o.Content), "\n")
		m.commitWrapped(lead, reason+took, m.th.danger)
	}
	return true
}
