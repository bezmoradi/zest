package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	maxWorkLines = 5000

	workTitle       = "The builder's work"
	workNothingYet  = "nothing to see yet"
	hintBuilderWork = "the builder is at work, and `%s` %s: wait for it, or empty the input and press Ctrl+C to stop it"
	hintCantLeave   = "the builder is at work, and %s " + endsSession + ": wait for it, or press Ctrl+C to stop it"
	runsBesideIt    = "would run beside it, in the same files"
	needsStillFiles = "needs files that stand still"
)

type buildWork struct {
	callID  string
	work    agentdomain.BuilderWork
	ended   bool
	told    string
	log     workLog
	calls   openCalls
	refused refusedCalls
	last    *lastOutput
	poll    *shellPoll
}

type workLog struct {
	blocks []func() string
	rows   []string
	drawn  int
	width  int
}

func (l *workLog) add(blocks []func() string) {
	l.blocks = append(l.blocks, blocks...)
	if over := len(l.blocks) - maxWorkLines; over > 0 {
		l.blocks = l.blocks[over:]
		l.drawn = max(l.drawn-over, 0)
	}
}

func (l *workLog) at(width int) []string {
	if l.width != width {
		l.rows, l.drawn, l.width = nil, 0, width
	}
	for _, draw := range l.blocks[l.drawn:] {
		if text := draw(); text != "" {
			l.rows = append(l.rows, strings.Split(text, "\n")...)
		}
	}
	l.drawn = len(l.blocks)
	if over := len(l.rows) - maxWorkLines; over > 0 {
		l.rows = l.rows[over:]
	}
	return l.rows
}

func (m *model) forgetBuild() {
	m.building, m.buildAsked = nil, ""
}

func (m *model) redrawWork() {
	if m.building != nil {
		m.building.log.width = 0
	}
}

func (m *model) builderWork() agentdomain.BuilderWork {
	if m.session.BuilderAside == nil {
		return agentdomain.BuilderWork{}
	}
	return m.session.BuilderAside.BuilderWork()
}

func (m *model) builderAtWork() bool {
	return m.builderWork().AtWork()
}

func (m *model) works() bool {
	return m.run != nil || m.builderAtWork()
}

func (m *model) buildShown() agentdomain.BuilderWork {
	if w := m.builderWork(); !m.building.ended && w.CallID == m.building.callID {
		return w
	}
	return m.building.work
}

func (m *model) buildOf(callID string) *buildWork {
	if callID == "" || callID != m.buildAsked {
		return nil
	}
	if m.building == nil || m.building.callID != callID {
		m.building = &buildWork{
			callID: callID, calls: newOpenCalls(), refused: refusedCalls{held: map[string]permission.Action{}},
			work: agentdomain.BuilderWork{CallID: callID},
		}
	}
	return m.building
}

func (m *model) onBuilderEvent(b *buildWork, ev agentdomain.Event) tea.Cmd {
	switch ev.Kind {
	case agentdomain.EventNotice, agentdomain.EventOutputLimitContinue:
		return m.onEvent(asOwn(ev))
	case agentdomain.EventCorrection:
		text := m.prose(ev.Text)
		read := "the builder read: \""
		m.commitNote(read+fit(m.revealLine(ev.Text), m.width-len(sideMargin)-len(read)-1)+"\"", asDetail)
		m.intoWork(b, func() { m.commitNote("from the main model: "+text, asValue) })
		return nil
	case agentdomain.EventAssistantText:
		m.intoWork(b, func() { m.commitAssistant(m.prose(ev.Text), "", 0) })
		return nil
	}
	var cmd tea.Cmd
	m.intoWork(b, func() { cmd = m.onEvent(asOwn(ev)) })
	m.hintPermissions()
	return cmd
}

func asOwn(ev agentdomain.Event) agentdomain.Event {
	ev.ParentCallID = ""
	return ev
}

func (m *model) intoWork(b *buildWork, draw func()) {
	verbosity := m.cfg.Verbosity
	run, calls, refused, last, poll, live, split := m.run, m.openCalls, m.refused, m.last, m.poll, m.live, m.liveSplit
	m.run, m.openCalls, m.refused, m.last, m.poll, m.live, m.liveSplit = nil, b.calls, b.refused, b.last, b.poll, nil, false
	m.inWork, m.cfg.Verbosity = true, VerbosityVerbose
	b.log.add(m.messagesOf(draw))
	m.inWork, m.cfg.Verbosity = false, verbosity
	b.calls, b.refused, b.last, b.poll = m.openCalls, m.refused, m.last, m.poll
	m.run, m.openCalls, m.refused, m.last, m.poll, m.live, m.liveSplit = run, calls, refused, last, poll, live, split
}

func (m *model) onBuildEnded(ev agentdomain.Event) tea.Cmd {
	b := m.buildOf(ev.CallID)
	if b == nil {
		return m.goOnAlone()
	}
	m.intoWork(b, m.settlePoll)
	b.work, b.ended, m.lastEnd = ev.Work, true, tabStateAfter(ev.Build.End)
	said, how := m.sanitize(ev.Build.Summary()), asCommand
	switch {
	case ev.Build.End.Reason == agentdomain.EndCancelled:
		said, how = "you stopped the builder", asWarning
	case ev.Build.Failed():
		how = asError
	}
	took := separator + agentdomain.FormatElapsed(ev.Work.Took) + agentdomain.CostAfter(separator, ev.Work.Spent)
	m.commitCall(buildCall, said+took, how)
	m.commitBuildReport(&ev.Build.Handoff)
	for _, c := range ev.Build.Corrections {
		if c.State == agentdomain.CorrectionTooLate {
			m.commitNote("too late, the builder had finished: \""+m.revealLine(c.Text)+"\"", asWarning)
		}
	}
	if m.builderWork().CallID != b.callID {
		m.forgetBuild()
	}
	return m.goOnAlone()
}

func (m *model) goOnAlone() tea.Cmd {
	if m.run != nil {
		return nil
	}
	return m.goOn(true, true)
}

func (m *model) reportWaits() bool {
	w := m.builderWork()
	return w.CallID != "" && w.Ended && (w.Restored || m.building != nil && m.building.callID == w.CallID && m.building.ended)
}

func (m *model) reportDue() bool {
	return m.reportWaits() && m.session.BuilderAside.ReportRefusal() == ""
}

func (m *model) deliverReport() tea.Cmd {
	m.unsteered()
	aside := m.session.BuilderAside
	return m.startWork(unlabeledRun, func(ctx context.Context) tea.Msg {
		return runDoneMsg{end: aside.Report(ctx)}
	})
}

func (m *model) tellReportWaits() {
	b := m.building
	if b == nil || !m.reportWaits() {
		return
	}
	if why := m.session.BuilderAside.ReportRefusal(); why != "" && why != b.told {
		b.told = why
		m.commitWarning(why)
	}
}

func (m *model) stopBuilder() {
	m.session.BuilderAside.StopBuilder()
}

func (m *model) refusedBesideBuilder(typed, why string) tea.Cmd {
	return m.setHint(fmt.Sprintf(hintBuilderWork, m.sanitize(typed), why), true)
}

func (m *model) noteBuilderAnswer(asked permission.ApprovalRequest, choice permission.Choice) {
	if m.building == nil || asked.Agent != agentdomain.BuilderAgent {
		return
	}
	said := "you allowed the builder's call: "
	if choice == permission.ChoiceDeny || choice == permission.ChoiceDenyBatch {
		said = "you refused the builder's call: "
	}
	m.commitNote(said+m.builderCall(asked.Action), asDetail)
}

func (m *model) builderCall(a permission.Action) string {
	step := agentdomain.StepOf(a)
	if step.What == "" {
		return m.revealLine(a.Tool)
	}
	if a.Kind == permission.ActionCommand || a.Kind == permission.ActionBuild {
		return m.revealLine(step.What)
	}
	return m.revealLine(a.Tool + " " + step.What)
}

func (m *model) builderStatus() screen.Builder {
	if m.building == nil {
		return screen.Builder{}
	}
	w := m.buildShown()
	s := screen.Builder{State: w.State(), Took: agentdomain.FormatElapsed(w.Took), Cost: w.Spent.Text(agentdomain.FormatRoundedDollars), Corrections: w.Corrections}
	s.Keys, s.FewerKeys = m.buildKeys()
	if w.AtWork() && !w.Stopping {
		verb, what := w.Step.Words(time.Now())
		s.State = strings.TrimSpace(verb + " " + m.revealLine(what))
	}
	return s
}

func (m *model) buildKeys() (all, fewer string) {
	enter := keysOpenWork
	if m.input.Value() != "" {
		enter = keysToMainModel
	}
	if m.run != nil || !m.builderAtWork() {
		return enter, enter
	}
	stop := m.stopDoes().says()
	return enter + separator + stop, stop
}

func (m *model) openWork() tea.Cmd {
	b := m.building
	if b == nil {
		return nil
	}
	m.clearHint()
	m.detail = &detailView{title: workTitle, follow: true, draw: func(int) ([]detailRow, []stretch) { return m.workRows(b), nil }}
	m.detail.now = func(d *detailView) bool {
		d.detail = m.workState(b)
		was := d.count
		d.count = len(b.log.at(m.width))
		return d.count != was || b.log.width != m.width
	}
	return nil
}

func (m *model) workState(b *buildWork) string {
	w := b.work
	if m.building == b {
		w = m.buildShown()
	}
	return w.State() + separator + agentdomain.FormatElapsed(w.Took) + agentdomain.CostAfter(separator, w.Spent)
}

func (m *model) workRows(b *buildWork) []detailRow {
	lines := b.log.at(m.width)
	if len(lines) == 0 {
		lines = m.look.noteLines(m.width, workNothingYet)
	}
	rows := make([]detailRow, len(lines))
	for i, line := range lines {
		rows[i] = detailRow{line: i, text: m.plain(line)}
	}
	return rows
}
