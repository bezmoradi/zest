package tui

import (
	"context"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	glyphRunning   = "•"
	reviewLabel    = "reviewing"
	noReviewHere   = "/review isn't available here"
	reviewKeys     = "Tab to stop one" + separator + "Ctrl+C to stop all"
	reviewTitle    = "/review of "
	reviewNoBase   = "no base"
	reviewDoneFmt  = "✓ %d done"
	reviewPickKeys = "Up/Down to pick" + separator + "s to stop" + separator + "Tab or Esc to go back"
	hintMergeStop  = "the merge can't be stopped by itself: Ctrl+C stops the whole review"
)

type reviewDoneMsg struct{ end agentdomain.ReviewEnd }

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
	return m.startWork(reviewLabel, func(ctx context.Context) tea.Msg {
		return reviewDoneMsg{end: reviewer.Review(ctx, req)}
	})
}

func (m *model) onReviewProgress(p agentdomain.ReviewProgress) {
	m.review = &p
}

func (m *model) onReviewDone(end agentdomain.ReviewEnd) tea.Cmd {
	cmd := m.onRunDone()
	p := m.review
	m.review, m.picking, m.picked = nil, false, 0
	switch {
	case end.Refused != "":
		m.commitUsage(m.sanitize(end.Refused))
		return tea.Batch(cmd, m.afterRun(false))
	case p != nil && p.Outcome == agentdomain.ReviewFinished:
		m.commitDone([]span{{m.sanitize(p.Summary), m.th.plain}})
		m.commitAssistant(m.prose(p.Report), "", 0)
	case p != nil && (p.Outcome == agentdomain.ReviewStopped || p.Outcome == agentdomain.ReviewAtLimit):
		m.commitNotice(m.sanitize(p.Summary))
		if p.Path != "" {
			m.commitInfo([]span{{"Saved to ", m.th.muted}, {m.sanitize(p.Path), m.th.plain}})
		}
	default:
		m.commitEnd(end.RunEnd)
	}
	next := m.afterRun(end.Reason == agentdomain.EndFinished)
	return tea.Batch(cmd, next, m.notifyRunEnd(end.RunEnd))
}

func (m *model) reviewRowSpans(r agentdomain.ReviewRow, now time.Time, doing, cost, elapsed bool) []span {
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
	parts := []span{mark, {m.sanitize(r.Name), th.strong}}
	if result := r.Result(); result != "" && doing {
		parts = append(parts, span{separator, th.rule}, span{m.sanitize(result), style})
	}
	if cost {
		parts = append(parts, span{separator, th.rule}, span{agentdomain.FormatMicroUSD(r.CostMicroUSD), th.muted})
	}
	if elapsed {
		at := now
		if at.IsZero() {
			at = r.Ended
		}
		parts = append(parts, span{separator, th.rule}, span{agentdomain.FormatElapsed(r.Elapsed(at)), th.muted})
	}
	return parts
}

func (m *model) reviewLines(frame string) []string {
	th := m.th
	p := m.review
	what, base := "the change", reviewNoBase
	started := m.run.started
	if p != nil {
		what, base = m.sanitize(p.What), m.sanitize(p.Base)
		if !p.Started.IsZero() {
			started = p.Started
		}
	}
	if m.run.stopping {
		return []string{spans(span{frame + " ", th.warning}, span{"stopping the review" + ellipsis, th.warning})}
	}
	header := fit(spans(
		span{frame + " ", th.accent},
		span{reviewTitle + what + " ", th.plain},
		span{"(base " + base + ") ", th.muted},
		span{elapsedSince(started), th.muted},
		span{separator, th.rule},
		span{reviewKeys, th.muted},
	), m.width)
	if p == nil {
		return []string{header}
	}
	return append([]string{header}, m.reviewRows(*p, m.reviewRoom())...)
}

func (m *model) reviewRoom() int {
	return max(m.height/2-1, 1)
}

func pickable(p agentdomain.ReviewProgress, room int) (rows []agentdomain.ReviewRow, folded int) {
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

func (m *model) reviewRows(p agentdomain.ReviewProgress, room int) []string {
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
		if at := slices.IndexFunc(shown, func(r agentdomain.ReviewRow) bool { return m.picking && r.ID == m.picked }); at >= keep {
			start = at - keep + 1
		}
		more = len(shown) - keep
		shown = shown[start : start+keep]
	}
	var out []string
	if folded > 0 {
		out = append(out, spans(span{"  ", m.th.plain}, span{fmt.Sprintf(reviewDoneFmt, folded), m.th.success}))
	}
	for _, r := range shown {
		out = append(out, m.reviewRowLine(r, now))
	}
	if more > 0 {
		out = append(out, spans(span{fmt.Sprintf("  %s and %d more running", ellipsis, more), m.th.muted}))
	}
	return out
}

func (m *model) reviewRowLine(r agentdomain.ReviewRow, now time.Time) string {
	lead := span{"  ", m.th.plain}
	if m.picking && r.ID == m.picked {
		lead = span{glyphUser + " ", m.th.accent}
	}
	for _, keep := range [][3]bool{{true, true, true}, {false, true, true}, {false, false, true}} {
		line := spans(append([]span{lead}, m.reviewRowSpans(r, now, keep[0], keep[1], keep[2])...)...)
		if cellWidth(line) <= m.width {
			return line
		}
	}
	return cellTruncate(spans(append([]span{lead}, m.reviewRowSpans(r, now, false, false, false)...)...), max(m.width, 1), ellipsis)
}

func (m *model) canPick() bool {
	return m.run != nil && m.run.label == reviewLabel && !m.run.stopping && m.review != nil && len(m.review.Rows) > 0
}

func (m *model) startPicking() {
	rows, _ := pickable(*m.review, m.reviewRoom())
	if len(rows) == 0 {
		return
	}
	m.picking, m.picked = true, rows[0].ID
	if at := slices.IndexFunc(rows, func(r agentdomain.ReviewRow) bool { return !r.Finished() }); at >= 0 {
		m.picked = rows[at].ID
	}
}

func (m *model) pickKey(stroke string) tea.Cmd {
	if !m.canPick() {
		m.picking = false
		return nil
	}
	rows, _ := pickable(*m.review, m.reviewRoom())
	at := slices.IndexFunc(rows, func(r agentdomain.ReviewRow) bool { return r.ID == m.picked })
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
	case "s", "S":
		if at < 0 {
			return nil
		}
		r := rows[at]
		switch {
		case r.Finished():
		case r.Kind == agentdomain.MergeRow:
			return m.setHint(hintMergeStop, false)
		default:
			m.session.Reviewer.StopReviewRow(r.ID)
		}
	}
	return nil
}
