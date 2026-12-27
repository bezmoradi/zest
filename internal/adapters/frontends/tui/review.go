package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	glyphRunning  = "•"
	reviewLabel   = "reviewing"
	noReviewHere  = "/review isn't available here"
	reviewStop    = "Ctrl+C to stop"
	reviewStopAll = reviewStop + " all"
	reviewKeys    = "Tab to stop one" + separator + reviewStopAll
	reviewTitle   = "/review of "
	reviewDoneFmt = "✓ %d done"
	reviewGap     = "  "
	reviewNameMin = 20
)

var reviewPickKeys = []string{
	"Up/Down to pick" + separator + "x to stop" + separator + "Tab or Esc to go back",
	"x to stop" + separator + "Esc to go back",
	"Esc to go back",
}

type reviewDoneMsg struct {
	end agentdomain.PanelEnd
	use string
}

func (m *model) reviewCommand(text string) tea.Cmd {
	focus, err := agentdomain.ReviewFocus(text)
	if err != nil {
		m.commitUsage(m.sanitize(err.Error()))
		return nil
	}
	reviewer := m.session.Reviewer
	if reviewer == nil {
		m.commitUsage(noReviewHere)
		return nil
	}
	req := agentdomain.ReviewRequest{Focus: focus}
	m.review = nil
	use := m.takeUse()
	return m.startWork(reviewLabel, func(ctx context.Context) tea.Msg {
		return reviewDoneMsg{end: reviewer.Review(ctx, req), use: use}
	})
}

func (m *model) onReviewProgress(p agentdomain.PanelProgress) {
	m.review = &p
}

func (m *model) onReviewDone(msg reviewDoneMsg) tea.Cmd {
	return m.onPanelDone(msg.end, msg.use, m.commitReview)
}

func (m *model) onPanelDone(end agentdomain.PanelEnd, use string, show func(*agentdomain.PanelProgress, agentdomain.RunEnd)) tea.Cmd {
	if end.Refused == "" {
		m.countUse(use)
	}
	cmd := m.onRunDone()
	p := m.review
	m.review, m.picking, m.picked = nil, false, 0
	if end.Refused != "" {
		m.commitWrapped(span{glyphError + " ", m.th.danger.Bold(true)}, m.sanitize(end.Refused), m.th.danger)
		return tea.Batch(cmd, m.goOn(false, true))
	}
	show(p, end.RunEnd)
	next := m.goOn(end.Reason == agentdomain.EndFinished, end.Reason != agentdomain.EndCancelled)
	m.notifyRunEnd(end.RunEnd)
	return tea.Batch(cmd, next)
}

func (m *model) commitReview(p *agentdomain.PanelProgress, end agentdomain.RunEnd) {
	switch {
	case p != nil && p.Outcome == agentdomain.PanelFinished:
		if p.Review.Partial {
			m.commitNotice(m.sanitize(p.Summary))
		} else {
			m.commitDone([]span{{m.sanitize(p.Summary), m.th.plain}})
		}
		m.commitAssistant(m.prose(p.Report), "", 0)
	case p != nil && (p.Outcome == agentdomain.PanelStopped || p.Outcome == agentdomain.PanelAtLimit):
		m.commitNotice(m.sanitize(p.Summary))
		if p.Review.Path != "" {
			m.commitInfo([]span{{"Saved to ", m.th.muted}, {m.sanitize(p.Review.Path), m.th.plain}})
		}
	default:
		m.commitEnd(end)
		m.resume = ""
	}
}

type reviewColumns struct {
	name, cost, elapsed int
}

func (m *model) reviewColumnsOf(rows []agentdomain.PanelRow, now time.Time) reviewColumns {
	var c reviewColumns
	for _, r := range rows {
		c.name = max(c.name, cellWidth(m.sanitize(r.Name)))
		c.cost = max(c.cost, len(agentdomain.FormatRoundedDollars(r.CostMicroUSD)))
		c.elapsed = max(c.elapsed, len(rowElapsed(r, now)))
	}
	c.name = min(c.name, max(m.width/3, reviewNameMin))
	return c
}

func rowElapsed(r agentdomain.PanelRow, now time.Time) string {
	at := now
	if at.IsZero() {
		at = r.Ended
	}
	return agentdomain.FormatElapsed(r.Elapsed(at))
}

func padLeft(text string, width int) string {
	return strings.Repeat(" ", max(width-cellWidth(text), 0)) + text
}

func (m *model) reviewRowSpans(r agentdomain.PanelRow, now time.Time, cols reviewColumns) []span {
	th := m.th
	mark, style := span{glyphRunning + " ", th.accent}, th.plain
	switch r.State {
	case agentdomain.RowDone:
		mark = span{glyphDone + " ", th.success}
	case agentdomain.RowStopped:
		mark, style = span{glyphNotice + " ", th.warning}, th.warning
	case agentdomain.RowFailed:
		mark, style = span{glyphError + " ", th.danger}, th.danger
	}
	name := m.sanitize(r.Name)
	if cellWidth(name) > cols.name {
		name = cellTruncate(name, cols.name, ellipsis)
	}
	parts := []span{
		mark,
		{name, th.strong},
		{strings.Repeat(" ", cols.name-cellWidth(name)) + reviewGap, th.plain},
	}
	if !m.cfg.CostUnseen {
		parts = append(parts, span{padLeft(agentdomain.FormatRoundedDollars(r.CostMicroUSD), cols.cost), th.muted}, span{reviewGap, th.plain})
	}
	parts = append(parts, span{padLeft(rowElapsed(r, now), cols.elapsed), th.muted})
	if result := r.Shown(now); result != "" {
		parts = append(parts, span{reviewGap, th.plain}, span{m.sanitize(result), style})
	}
	return parts
}

func (m *model) reviewLines(frame string) []string {
	th := m.th
	p := m.review
	title, what, base, stopping := reviewTitle, "the change", "", "stopping the review"
	started := m.run.started
	if p != nil {
		what = m.sanitize(p.Review.What)
		if p.Agent != "" {
			title, what, stopping = agentPrefix, m.reveal(p.Agent), "stopping the agent"
		}
		if p.Review.Base != "" {
			base = "(base " + m.sanitize(p.Review.Base) + ") "
		}
		if !p.Started.IsZero() {
			started = p.Started
		}
	}
	if m.run.stopping {
		return []string{spans(span{frame + " ", th.warning}, span{stopping, th.warning})}
	}
	lead := cellWidth(frame + " ")
	elapsed := elapsedSince(started)
	named := title + what + " " + base + elapsed
	shortWhat := fit(what, m.width-lead-cellWidth(title+" "+elapsed))
	short := []span{{title + shortWhat + " ", th.plain}, {elapsed, th.muted}}
	parts := []span{{title + what + " ", th.plain}, {base, th.muted}, {elapsed, th.muted}}
	keys, fewer := reviewStop, reviewStop
	if m.canPick() {
		keys, fewer = reviewKeys, reviewStopAll
	}
	switch {
	case cellWidth(named+separator+keys) <= m.width-lead:
	case cellWidth(named+separator+fewer) <= m.width-lead:
		keys = fewer
	default:
		parts, keys = short, fewer
	}
	rows := keyRows(append(parts, span{separator, th.rule}, span{keys, th.muted}), th.rule, m.width-lead)
	indent := strings.Repeat(" ", lead)
	header := barred(indent, rows)
	header[0] = th.accent.Render(frame+" ") + strings.TrimPrefix(header[0], indent)
	if p == nil {
		return header
	}
	return append(header, m.reviewRows(*p, m.reviewRoom())...)
}

func (m *model) reviewRoom() int {
	return max(m.height/2-1, 1)
}

func pickable(p agentdomain.PanelProgress, room int) (rows []agentdomain.PanelRow, folded int) {
	if len(p.Rows) <= room {
		return p.Rows, 0
	}
	for _, r := range p.Rows {
		if r.Finished() {
			folded++
		} else {
			rows = append(rows, r)
		}
	}
	return rows, folded
}

func (m *model) reviewRows(p agentdomain.PanelProgress, room int) []string {
	now := time.Now()
	shown, folded := pickable(p, room)
	limit := room
	if folded > 0 {
		limit--
	}
	more := 0
	if len(shown) > limit {
		keep := max(limit-1, 0)
		start := 0
		if at := slices.IndexFunc(shown, func(r agentdomain.PanelRow) bool { return m.picking && r.ID == m.picked }); at >= keep {
			start = at - keep + 1
		}
		more = len(shown) - keep
		shown = shown[start : start+keep]
	}
	var out []string
	if folded > 0 {
		out = append(out, spans(span{"  ", m.th.plain}, span{fmt.Sprintf(reviewDoneFmt, folded), m.th.success}))
	}
	cols := m.reviewColumnsOf(shown, now)
	for _, r := range shown {
		out = append(out, m.reviewRowLine(r, now, cols))
	}
	if more > 0 {
		out = append(out, spans(span{fmt.Sprintf("  and %d more running", more), m.th.muted}))
	}
	return out
}

func (m *model) reviewRowLine(r agentdomain.PanelRow, now time.Time, cols reviewColumns) string {
	lead := span{"  ", m.th.plain}
	if m.picking && r.ID == m.picked {
		lead = span{glyphUser + " ", m.th.accentRegular}
	}
	return fit(spans(append([]span{lead}, m.reviewRowSpans(r, now, cols)...)...), m.width)
}

func (m *model) canPick() bool {
	return m.run != nil && m.run.label == reviewLabel && !m.run.stopping && m.review != nil && slices.ContainsFunc(m.review.Rows, func(r agentdomain.PanelRow) bool { return r.Kind == agentdomain.AdjudicatorRow })
}

func (m *model) startPicking() {
	rows, _ := pickable(*m.review, m.reviewRoom())
	if len(rows) == 0 {
		return
	}
	m.picking, m.picked = true, rows[0].ID
	if at := slices.IndexFunc(rows, func(r agentdomain.PanelRow) bool { return !r.Finished() }); at >= 0 {
		m.picked = rows[at].ID
	}
}

func (m *model) pickKey(stroke string) tea.Cmd {
	if !m.canPick() {
		m.picking = false
		return nil
	}
	rows, _ := pickable(*m.review, m.reviewRoom())
	at := slices.IndexFunc(rows, func(r agentdomain.PanelRow) bool { return r.ID == m.picked })
	switch stroke {
	case "ctrl+c":
		m.picking = false
		return m.interrupt()
	case "tab", "esc":
		m.picking = false
	case "up":
		if len(rows) > 0 {
			m.picked = rows[max(at-1, 0)].ID
		}
	case "down":
		if len(rows) > 0 {
			m.picked = rows[min(at+1, len(rows)-1)].ID
		}
	case "x", "shift+x":
		if at < 0 {
			return nil
		}
		m.session.Reviewer.StopReviewRow(rows[at].ID)
	}
	return nil
}
