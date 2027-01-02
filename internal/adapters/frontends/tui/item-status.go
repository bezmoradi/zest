package tui

import (
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

func (m *model) status() screen.Status {
	s := screen.Status{
		Folder:          m.reveal(shortPath(m.session.Info.Root, m.home)),
		Model:           m.friendlyModel(m.session.Info.Model),
		Effort:          m.reveal(m.cfg.Effort.Effort()),
		HasEffortLevels: len(m.cfg.EffortLevels(m.session.Info.Model)) > 0,
		Context:         m.contextStatus(),
		Cost:            m.costStatus(),
		Shells:          m.runningShells(),
		DraftKept:       m.keepsDraft(),
		Builder:         m.builderStatus(),
	}
	return s
}

func (m *model) contextStatus() screen.Context {
	if m.session.Context == nil {
		return screen.Context{}
	}
	fill := m.session.Context.ContextFill()
	percent, known := fill.Percent()
	usage := m.cfg.Display.ContextUsage
	return screen.Context{
		Shown:      known && usage != ContextUsageOff && (usage == ContextUsageAlways || fill.WorthShowing()),
		Percent:    percent,
		NearlyFull: fill.NearlyFull(),
	}
}

func (m *model) costStatus() screen.Cost {
	c := screen.Cost{
		Plan:    m.cfg.Plan.Name,
		Session: m.spent.Text(agentdomain.FormatRoundedDollars),
	}
	c.Unknown = m.opening != nil || m.cfg.Plan.Name != "" || c.Session == ""
	if limit := m.cfg.MaxRunCostMicroUSD; m.run != nil && limit > 0 {
		c.Run = m.spent.Since(m.run.startSpent).Text(agentdomain.FormatRoundedDollars)
		c.Unknown = c.Unknown || c.Run == ""
		c.Limit = conversation.FormatDollars(limit)
	}
	return c
}
