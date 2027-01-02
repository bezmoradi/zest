package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	reviewLabel   = "reviewing"
	reviewStopAll = keysStopRun + " all"
	reviewKeys    = "Tab to stop one" + separator + reviewStopAll
	reviewTitle   = "`/review` of "
)

const (
	reviewPrefix = "/review "
	mentionMark  = "@"
)

var reviewTargets = []slashCommand{
	{key: "/review", about: "What main doesn't have, uncommitted work too", fill: "/review", during: waits(startsRun)},
	{key: "/review uncommitted", about: "Only the uncommitted work", fill: "/review uncommitted", during: waits(startsRun)},
	{key: "/review @<file>", about: "One whole file, such as a plan", fill: "/review " + mentionMark, during: waits(startsRun)},
}

var reviewPickKeys = []string{
	keysMove + separator + keysStopIt + separator + "Tab or " + keysBack,
	keysStopIt + separator + keysBack,
	keysBack,
}

type reviewDoneMsg struct {
	end agentdomain.PanelEnd
	use string
}

func reviewChoices(typed string) []slashCommand {
	var items []slashCommand
	for _, c := range reviewTargets {
		if typed == reviewPrefix || strings.HasPrefix(c.name(), typed) {
			items = append(items, c)
		}
	}
	if len(items) == 1 && items[0].name() == typed {
		return nil
	}
	return items
}

func (m *model) reviewCommand(text string) tea.Cmd {
	focus, err := agentdomain.ReviewFocus(text)
	if err != nil {
		m.commitError(m.errorText(err))
		return nil
	}
	reviewer := m.session.Reviewer
	req := agentdomain.ReviewRequest{Typed: focus}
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
	cmd := m.onRunDone(end.RunEnd)
	p := m.review
	m.review, m.picking, m.picked = nil, false, 0
	if end.Refused != "" {
		m.commitError(m.outside().holding(end.Own, end.Refused))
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
			m.commitWarning(m.sanitize(p.Summary))
		} else {
			m.commitDone([]cell{{m.sanitize(p.Summary), asValue}})
		}
		m.commitAssistant(m.prose(p.Report), "", 0)
	case p != nil && (p.Outcome == agentdomain.PanelStopped || p.Outcome == agentdomain.PanelAtLimit):
		m.commitWarning(m.sanitize(p.Summary))
		if p.Review.Path != "" {
			m.commitInfo([]cell{{"Saved to ", asDetail}, {m.sanitize(p.Review.Path), asValue}})
		}
	default:
		m.commitEnd(end)
		m.resume = ""
	}
}

func rowElapsed(r agentdomain.PanelRow, now time.Time) string {
	at := now
	if at.IsZero() {
		at = r.Ended
	}
	return agentdomain.FormatElapsed(r.Elapsed(at))
}

func (m *model) reviewRow(r agentdomain.PanelRow, now time.Time, costs bool) screen.Record {
	row := screen.Record{Name: m.sanitize(r.Name), State: screen.Running}
	how := screen.Muted
	switch r.State {
	case agentdomain.RowDone:
		row.State = screen.Ended
	case agentdomain.RowStopped:
		row.State, how = screen.Stopped, screen.Warning
	case agentdomain.RowFailed:
		row.State, how = screen.Failed, screen.Failure
	}
	if costs {
		row.Values = append(row.Values, number(r.Cost.Text(agentdomain.FormatRoundedDollars)))
	}
	row.Values = append(row.Values, number(rowElapsed(r, now)))
	if result := r.Shown(now); result != "" {
		row.Text = []screen.Value{value(how, m.sanitize(result))}
	}
	return row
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
			base = " (base " + m.sanitize(p.Review.Base) + ")"
		}
		if !p.Started.IsZero() {
			started = p.Started
		}
	}
	if m.run.stopping {
		return m.stoppingLines(frame, stopping)
	}
	lead := cellWidth(frame + " ")
	elapsed := elapsedSince(started)
	named := title + what + base + " " + elapsed
	shortWhat := fit(what, m.width-lead-th.proseWidth(title+" "+elapsed))
	style := m.look.pattern(screen.Working, screen.What).words
	parts := append(th.prose(title+what, style), span{base, th.muted})
	keys, fewer := keysStopRun, keysStopRun
	switch {
	case m.picking:
		keys = firstFitting(reviewPickKeys, m.width-lead)
		fewer = keys
	case m.canPick():
		keys, fewer = reviewKeys, reviewStopAll
	}
	switch {
	case th.proseWidth(named+separator+keys) <= m.width-lead:
	case th.proseWidth(named+separator+fewer) <= m.width-lead:
		keys = fewer
	default:
		parts, keys = th.prose(title+shortWhat, style), fewer
	}
	header := m.besideDots(frame, keyRows(m.look.workSpans(work{what: parts, joint: " ", elapsed: elapsed, keys: keys}), th.rule, m.width-lead))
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
	costs := m.cfg.Plan.Name == "" && !slices.ContainsFunc(shown, func(r agentdomain.PanelRow) bool { return r.Cost.Text(agentdomain.FormatRoundedDollars) == "" })
	var rows []screen.Record
	pick := -1
	if folded > 0 {
		rows = append(rows, screen.Record{State: screen.Ended, Text: details(fmt.Sprintf("%d done", folded))})
	}
	for _, r := range shown {
		if m.picking && r.ID == m.picked {
			pick = len(rows)
		}
		rows = append(rows, m.reviewRow(r, now, costs))
	}
	if more > 0 {
		rows = append(rows, screen.Record{Text: details(fmt.Sprintf("and %d more running", more))})
	}
	return cutRows(m.th, m.width, rows, pick)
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
	if pick, ok := moved(stroke, at, len(rows)); ok {
		m.picked = rows[pick].ID
		return nil
	}
	switch stroke {
	case "ctrl+c":
		m.picking = false
		return m.interrupt()
	case "tab", "esc":
		m.picking = false
	case "x":
		if at < 0 {
			return nil
		}
		m.session.Reviewer.StopReviewRow(rows[at].ID)
	}
	return nil
}
