package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const reviewerName = "adversarial reviewer"

var errNoReview = errors.New("/review isn't available here")

type reviewRun struct {
	rn           *run
	change       domain.ReviewChange
	focus        string
	ctx          context.Context
	stopAll      context.CancelFunc
	instructions domain.Instructions

	mu       sync.Mutex
	progress domain.ReviewProgress
	seq      int
	cancels  map[int]context.CancelFunc
	stopped  map[int]bool
	texts    map[int]string
	limit    domain.LimitKind
	err      error
	report   *domain.ReviewReport
	denied   []string
	ran      []domain.Unasked

	emitMu  sync.Mutex
	emitted int
}

func (r *Runner) Review(ctx context.Context, req domain.ReviewRequest) domain.ReviewEnd {
	if r.deps.Changes == nil || r.deps.ReviewTools == nil || r.deps.Reviews == nil || r.deps.FindingsTool == nil || r.deps.ReviewInstructions == nil {
		return domain.ReviewEnd{Refused: errNoReview.Error()}
	}
	rn, err := r.newRun(ctx)
	if err != nil {
		return domain.ReviewEnd{Refused: err.Error()}
	}
	defer r.endActiveRun()
	r.mu.Lock()
	req.Focus = domain.HideKeysInProse(req.Focus, r.cfg.HiddenKeys())
	req.Prompts = append(append(slices.Clone(r.cfg.EarlierPrompts), req.Prompts...), r.typed...)
	r.mu.Unlock()
	end := rn.review(req)
	end.ExitCode = domain.ExitCodeFor(end.RunEnd)
	return end
}

func (r *Runner) StopReviewRow(id int) bool {
	r.mu.Lock()
	rv := r.review
	r.mu.Unlock()
	if rv == nil {
		return false
	}
	return rv.stop(id)
}

func (r *Runner) setReview(rv *reviewRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.review = rv
}

func (r *Runner) reviewNote() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pendingReview
}

func (r *Runner) addTyped(text string) {
	if text == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.typed = append(r.typed, text)
}

func (r *Runner) lastTyped() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.typed) == 0 {
		return ""
	}
	return r.typed[len(r.typed)-1]
}

func (r *Runner) attachReview(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pendingReview = text
}

func (rn *run) review(req domain.ReviewRequest) (end domain.ReviewEnd) {
	started := time.Now()
	change, err := rn.deps.Changes.Find(rn.ctx, rn.cfg.SessionRoot)
	if err != nil {
		if refusal, ok := errors.AsType[*domain.ReviewRefusal](err); ok {
			return domain.ReviewEnd{Refused: refusal.Text}
		}
		if rn.ctx.Err() != nil {
			return domain.ReviewEnd{RunEnd: domain.CancelledEnd()}
		}
		return domain.ReviewEnd{Reason: domain.EndError, Message: "/review couldn't read the change: " + err.Error()}
	}
	change.Diff = domain.HideKeysInProse(change.Diff, rn.cfg.HiddenKeys())
	diffFile := ""
	if len(change.Diff) > domain.ReviewInlineMax {
		if diffFile, err = rn.saveReviewOutput("review-diff", started, change.Diff); err != nil {
			return domain.ReviewEnd{Reason: domain.EndError, Message: "/review couldn't save the change's diff: " + err.Error()}
		}
	}
	instructions := rn.deps.ReviewInstructions.Load(rn.ctx, rn.cfg.SessionRoot)
	for _, notice := range instructions.Notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return domain.ReviewEnd{RunEnd: outputError(err)}
		}
	}
	brief := domain.ReviewBrief{Change: change, Prompts: req.Prompts, Focus: req.Focus, DiffFile: diffFile, Now: started}.Text()
	ctx, cancel := context.WithCancel(rn.ctx)
	defer cancel()
	rv := &reviewRun{
		rn: rn, change: change, focus: req.Focus, ctx: ctx, stopAll: cancel, instructions: instructions,
		progress: domain.ReviewProgress{What: change.What(), Base: baseName(change), Started: started},
		cancels:  map[int]context.CancelFunc{}, stopped: map[int]bool{}, texts: map[int]string{},
	}
	rn.setReview(rv)
	defer rn.setReview(nil)
	defer func() { rv.tally(&end) }()

	if err := rn.reviewNotices(change, req.Focus); err != nil {
		return domain.ReviewEnd{RunEnd: outputError(err)}
	}

	id := rv.addRow(domain.ReviewerRow, reviewerName)
	intake := &findingsIntake{tool: rn.deps.FindingsTool}
	res := rv.guardedAgent(id, reviewerName, domain.ReviewerSystem(rn.deps.ReviewPrompts.Reviewer), brief, intake, agentTurn{})
	res.text = intake.ownText(res.text)
	rv.finishAgent(id, res, func(row *domain.ReviewRow) {
		switch {
		case intake.received:
			row.Findings = len(intake.findings.Findings)
		case strings.TrimSpace(res.text) == "":
			row.State, row.Why = domain.RowFailed, "it ended without a report"
		}
	})
	row := rv.row(id)
	report := &domain.ReviewReport{Change: change, Focus: req.Focus, Now: started, Judged: map[int]domain.Adjudication{}}
	if row.State == domain.RowDone {
		report.Found, report.NoList, report.OwnText = intake.findings, intake.noList(row.Why), res.text
		rv.report = report
	}
	if end, over := rv.interrupted(); over {
		return end
	}
	if row.State != domain.RowDone {
		return rv.failed(row.Why, res.end)
	}
	report.Nowhere, err = rn.deps.Changes.Nowhere(change, rn.cfg.SessionRoot, report.Found.Findings)
	if err != nil {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: "/review couldn't check that the findings' locations exist: " + err.Error()}); err != nil {
			return domain.ReviewEnd{RunEnd: outputError(err)}
		}
	}
	rv.adjudicate(change, report.Found.Findings, report.Judged)
	if end, over := rv.interrupted(); over {
		return end
	}
	head, changed, err := rn.deps.Changes.Moved(rn.ctx, change)
	report.Changed = changed
	if err != nil {
		report.HeadUnchecked = err.Error()
	} else {
		report.HeadMoved = domain.ReviewHeadMoved(change.Head, head)
	}
	return rv.finish(res.end)
}

func (rn *run) reviewNotices(change domain.ReviewChange, focus string) error {
	notices := []string{domain.ReviewStart(change)}
	if left := change.LeftOut(rn.deps.Sanitizer.RevealLine); left != "" {
		notices = append(notices, "left out of the diff the reviewer gets: "+left+".")
	}
	if domain.NamesOtherChange(focus) {
		notices = append(notices, domain.ReviewFocusNotice(change, focus))
	}
	if rn.Autopilot() {
		notices = append(notices, domain.ReviewAsksNotice)
	}
	for _, notice := range notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return err
		}
	}
	return nil
}

func baseName(c domain.ReviewChange) string {
	if c.Uncommitted {
		return "HEAD at " + c.Head
	}
	if c.Base == "" {
		return ""
	}
	return c.Base + " at " + c.BaseCommit
}

func (rn *run) saveReviewOutput(name string, at time.Time, text string) (string, error) {
	w, path, err := rn.deps.Outputs.CreateOutput(rn.cfg.SessionID, name+"-"+at.UTC().Format("20060102-150405")+"-"+rn.id)
	if err != nil {
		return "", err
	}
	_, werr := w.Write([]byte(text))
	return path, errors.Join(werr, w.Close())
}

func (rv *reviewRun) addRow(kind domain.ReviewRowKind, name string) int {
	rv.mu.Lock()
	id := len(rv.progress.Rows) + 1
	rv.progress.Rows = append(rv.progress.Rows, domain.ReviewRow{ID: id, Kind: kind, Name: name, State: domain.RowRunning, Doing: domain.DoingThinking, Started: time.Now(), Findings: -1})
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	rv.emit(snap)
	return id
}

func (rv *reviewRun) row(id int) domain.ReviewRow {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	return rv.progress.Rows[id-1]
}

func (rv *reviewRun) update(id int, change func(*domain.ReviewRow)) {
	rv.mu.Lock()
	row := &rv.progress.Rows[id-1]
	before := *row
	change(row)
	if *row == before {
		rv.mu.Unlock()
		return
	}
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	rv.emit(snap)
}

func (rv *reviewRun) waiting(id int, w conversation.Wait) {
	if domain.ShowsWait(w) {
		rv.update(id, func(row *domain.ReviewRow) { row.Waiting = domain.NewRetryWait(w) })
	}
}

func (rv *reviewRun) snapshotLocked() reviewSnapshot {
	rv.seq++
	return reviewSnapshot{seq: rv.seq, progress: rv.progress.Clone()}
}

type reviewSnapshot struct {
	seq      int
	progress domain.ReviewProgress
}

func (rv *reviewRun) emit(s reviewSnapshot) {
	rv.emitMu.Lock()
	defer rv.emitMu.Unlock()
	if s.seq <= rv.emitted {
		return
	}
	rv.emitted = s.seq
	if err := rv.rn.emit(domain.Event{Kind: domain.EventReview, Review: s.progress}); err != nil {
		rv.fail(fmt.Errorf("writing output: %w", err))
	}
}

func (rv *reviewRun) fail(err error) {
	rv.mu.Lock()
	if rv.err == nil {
		rv.err = err
	}
	rv.mu.Unlock()
	rv.stopAll()
}

func (rv *reviewRun) stop(id int) bool {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	if id < 1 || id > len(rv.progress.Rows) {
		return false
	}
	row := rv.progress.Rows[id-1]
	if row.Finished() || row.Kind == domain.ReviewerRow {
		return false
	}
	rv.stopped[id] = true
	if cancel, ok := rv.cancels[id]; ok {
		cancel()
	}
	return true
}

func (rv *reviewRun) usage(id int, u conversation.Usage) {
	rn := rv.rn
	rv.mu.Lock()
	if err := rn.recordUsage(u); err != nil && rv.err == nil {
		rv.err = err
	}
	rn.usageMu.Lock()
	rn.budget.AddCost(u.CostMicroUSD)
	total, over := rn.budget.CostMicroUSD(), rn.budget.OverCost()
	notice := hasPriceNotice(u) && !rn.priceNoticeShown
	rn.priceNoticeShown = rn.priceNoticeShown || notice
	rn.usageMu.Unlock()
	rv.progress.Rows[id-1].CostMicroUSD += max(u.CostMicroUSD, 0)
	hit := over && rv.limit == domain.LimitNone
	if hit {
		rv.limit = domain.LimitCost
	}
	failed := rv.err != nil
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	rv.emitMu.Lock()
	err := rn.emit(domain.Event{Kind: domain.EventUsage, Usage: u, UsageAside: true, RunCostMicroUSD: total})
	if err == nil && notice {
		err = rn.emit(domain.Event{Kind: domain.EventNotice, Text: unpricedNotice(u)})
	}
	rv.emitMu.Unlock()
	rv.emit(snap)
	if err != nil {
		rv.fail(fmt.Errorf("writing output: %w", err))
	}
	if hit || failed {
		rv.stopAll()
	}
}

func (rv *reviewRun) guardedAgent(id int, asker, system, brief string, findings *findingsIntake, turn agentTurn) (res agentResult) {
	defer func() {
		if p := recover(); p != nil {
			res = agentResult{end: domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("it crashed: %v", p)}}
		}
	}()
	return rv.agent(id, asker, system, brief, findings, turn)
}

func (rv *reviewRun) agent(id int, asker, system, brief string, findings *findingsIntake, turn agentTurn) agentResult {
	ctx, cancel := context.WithCancel(rv.ctx)
	defer cancel()
	rn := rv.rn
	rv.mu.Lock()
	rv.cancels[id] = cancel
	if rv.stopped[id] {
		cancel()
	}
	rn.usageMu.Lock()
	limits := rn.budget.HelperLimits()
	rn.usageMu.Unlock()
	rv.mu.Unlock()
	limits.MaxRunCostMicroUSD = 0
	sink := &rowSink{rv: rv, id: id, findings: findings}
	inner := rn.helper(helperRun{
		tools:        rn.deps.ReviewTools,
		approver:     labelledApprover{inner: rn.deps.Approver, label: func(req *permission.ApprovalRequest) { req.Asker = asker }},
		sink:         sink,
		system:       system,
		limits:       limits,
		parentCallID: fmt.Sprintf("review-%d", id),
		savedOutput:  true,
		toolRecords:  true,
		instructions: rn.deps.ReviewInstructions,
		loaded:       rv.instructions,
		findings:     findings,
		answerBegun:  turn.begun,
	})
	rv.await(ctx, id, turn)
	end := inner.Run(ctx, domain.Prompt{Text: brief})
	rv.countUnasked(end)
	if end.Reason == domain.EndFinished && findings.missing() {
		findings.reminded = true
		rv.update(id, func(row *domain.ReviewRow) { row.Doing = domain.DoingThinking })
		findings.reminderEnd = inner.Run(ctx, domain.Prompt{Text: domain.FindingsMissingPrompt()})
		rv.countUnasked(findings.reminderEnd)
	}
	return agentResult{text: sink.answer, end: end, limits: limits}
}

type agentTurn struct {
	after <-chan struct{}
	begun func()
}

func (rv *reviewRun) await(ctx context.Context, id int, turn agentTurn) {
	if turn.after == nil {
		return
	}
	select {
	case <-turn.after:
		rv.update(id, func(row *domain.ReviewRow) { row.Doing = domain.DoingThinking })
	case <-ctx.Done():
	}
}

type agentResult struct {
	text   string
	end    domain.RunEnd
	limits domain.Limits
}

func (rv *reviewRun) finishAgent(id int, res agentResult, done func(*domain.ReviewRow)) {
	rv.mu.Lock()
	rv.texts[id] = res.text
	stopped := rv.stopped[id]
	limited := rv.limit != domain.LimitNone
	rv.mu.Unlock()
	rv.update(id, func(row *domain.ReviewRow) {
		row.Ended, row.Doing = time.Now(), ""
		switch {
		case stopped:
			row.State = domain.RowStopped
		case res.end.Reason == domain.EndCancelled && limited:
			row.State, row.Why = domain.RowStopped, "stopped at the run's spending limit"
		case res.end.Reason == domain.EndCancelled:
			row.State = domain.RowStopped
		case res.end.Reason == domain.EndFinished || (res.end.Reason == domain.EndLimit && strings.TrimSpace(res.text) != ""):
			row.State = domain.RowDone
			if res.end.Reason == domain.EndLimit {
				row.Why = "it stopped at " + domain.HelperLimitName(res.end.Limit, res.limits) + ", so its report is the summary it wrote then"
			}
			done(row)
		case res.end.Reason == domain.EndLimit:
			row.State, row.Why = domain.RowFailed, "stopped at "+domain.HelperLimitName(res.end.Limit, res.limits)
		default:
			row.State, row.Why = domain.RowFailed, res.end.Message
		}
	})
}

func (rv *reviewRun) interrupted() (domain.ReviewEnd, bool) {
	rv.mu.Lock()
	err, limit := rv.err, rv.limit
	rv.mu.Unlock()
	switch {
	case err != nil:
		return domain.ReviewEnd{Reason: domain.EndError, Message: err.Error()}, true
	case limit != domain.LimitNone:
		return rv.halt(domain.ReviewAtLimit, domain.RunEnd{Reason: domain.EndLimit, Limit: limit, Message: rv.rn.budget.Describe(limit)}), true
	case rv.rn.ctx.Err() != nil:
		return rv.halt(domain.ReviewStopped, domain.CancelledEnd()), true
	}
	return domain.ReviewEnd{}, false
}

func (rv *reviewRun) appendix() string {
	if rv.report.NoList != "" {
		return ""
	}
	rv.mu.Lock()
	defer rv.mu.Unlock()
	var texts []domain.NamedReport
	for _, row := range rv.progress.Rows {
		if t := rv.texts[row.ID]; strings.TrimSpace(t) != "" {
			texts = append(texts, domain.NamedReport{Name: row.Name, Text: t})
		}
	}
	return domain.ReviewAppendix(texts)
}

func (rv *reviewRun) rows() []domain.ReviewRow {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	return slices.Clone(rv.progress.Rows)
}

func (rv *reviewRun) halt(outcome domain.ReviewOutcome, end domain.RunEnd) domain.ReviewEnd {
	path := ""
	if rv.report != nil {
		rv.report.Unapproved = rv.unapproved()
		sanitizer := rv.rn.deps.Sanitizer
		heading := "# Review stopped by you\n"
		if outcome == domain.ReviewAtLimit {
			heading = "# Review stopped at the run's spending limit\n"
		}
		p, err := rv.save(heading + rv.change.LeftOutLine(sanitizer.RevealLine) + sanitizer.Prose(domain.ReviewRowsList(rv.rows())+rv.report.Body(sanitizer.RevealLine)+rv.appendix()))
		if err != nil {
			return domain.ReviewEnd{Reason: domain.EndError, Message: "saving what the review had found: " + err.Error()}
		}
		path = p
	}
	why := "stopped by you"
	if outcome == domain.ReviewAtLimit {
		why = strings.TrimPrefix(end.Message, "the run ")
	}
	summary := domain.ReviewStoppedSummary(why, rv.report != nil)
	rv.mu.Lock()
	rv.progress.Outcome, rv.progress.Summary, rv.progress.Path = outcome, summary, path
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	if err := rv.record("", outcome, path); err != nil {
		return domain.ReviewEnd{RunEnd: journalEnd(err)}
	}
	rv.emit(snap)
	return domain.ReviewEnd{RunEnd: end}
}

func (rv *reviewRun) countUnasked(end domain.RunEnd) {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	rv.ran = domain.MergeUnasked(rv.ran, end.Unasked)
}

func (rv *reviewRun) refuse(call string) {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	rv.denied = append(rv.denied, call)
}

func (rv *reviewRun) unapproved() []string {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	return slices.Clone(rv.denied)
}

func (rv *reviewRun) tally(end *domain.ReviewEnd) {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	end.Denied, end.Ran = len(rv.denied), rv.ran
}

func (rv *reviewRun) failed(why string, reviewer domain.RunEnd) domain.ReviewEnd {
	end := domain.RunEnd{Reason: domain.EndError, Message: "the " + reviewerName + " failed: " + why}
	rv.mu.Lock()
	rv.progress.Outcome, rv.progress.Summary = domain.ReviewFailed, "review failed: "+end.Message
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	if err := rv.record("", domain.ReviewFailed, ""); err != nil {
		return domain.ReviewEnd{RunEnd: journalEnd(err)}
	}
	rv.emit(snap)
	short := domain.ReviewShortfall{}
	switch reviewer.Reason {
	case domain.EndRefused, domain.EndContextLimit, domain.EndLimit:
		short = domain.ReviewShortfall{Reason: reviewer.Reason, Limit: reviewer.Limit, Why: end.Message}
	}
	return domain.ReviewEnd{RunEnd: end, Shortfall: short}
}

func (rv *reviewRun) save(text string) (string, error) {
	w, path, err := rv.rn.deps.Reviews.CreateReview(rv.rn.cfg.SessionID)
	if err != nil {
		return "", err
	}
	_, werr := w.Write([]byte(text))
	return path, errors.Join(werr, w.Close())
}

func (rv *reviewRun) finish(reviewer domain.RunEnd) domain.ReviewEnd {
	rn, report := rv.rn, rv.report
	w, path, err := rn.deps.Reviews.CreateReview(rn.cfg.SessionID)
	if err != nil {
		return domain.ReviewEnd{Reason: domain.EndError, Message: "saving the review: " + err.Error()}
	}
	report.Path, report.Unapproved = path, rv.unapproved()
	serious, _ := report.Serious()
	sanitizer := rn.deps.Sanitizer
	text := sanitizer.Prose(report.Text(sanitizer.RevealLine))
	full := text + sanitizer.Prose(rv.appendix())
	_, werr := w.Write([]byte(full))
	if err := errors.Join(werr, w.Close()); err != nil {
		return domain.ReviewEnd{Reason: domain.EndError, Message: "saving the review: " + err.Error()}
	}
	copyPath, err := rn.saveReviewOutput("review", rv.progress.Started, full)
	if err != nil {
		return domain.ReviewEnd{Reason: domain.EndError, Message: "saving the review's copy for the model: " + err.Error()}
	}
	if err := rv.record(text, domain.ReviewFinished, path); err != nil {
		return domain.ReviewEnd{RunEnd: journalEnd(err)}
	}
	rn.attachReview(domain.ReviewAttachment(text, copyPath))
	rv.mu.Lock()
	cost := rn.budget.CostMicroUSD()
	rv.progress.Outcome, rv.progress.Report, rv.progress.Path = domain.ReviewFinished, text, path
	rv.progress.Partial, rv.progress.Serious = report.NoList != "", serious
	rv.progress.Summary = report.Summary(time.Since(rv.progress.Started), cost)
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	rv.emit(snap)
	if end, over := rv.interrupted(); over && end.Reason == domain.EndError {
		return end
	}
	return domain.ReviewEnd{Reason: domain.EndFinished, Shortfall: shortfall(report, reviewer), Serious: serious}
}

func shortfall(report *domain.ReviewReport, reviewer domain.RunEnd) domain.ReviewShortfall {
	gap := report.Gap()
	switch {
	case gap == "":
		return domain.ReviewShortfall{}
	case report.NoList != "" && reviewer.Reason == domain.EndLimit:
		return domain.ReviewShortfall{Reason: domain.EndLimit, Limit: reviewer.Limit, Why: gap}
	}
	return domain.ReviewShortfall{Reason: domain.EndError, Why: gap}
}

func (rv *reviewRun) record(text string, outcome domain.ReviewOutcome, path string) error {
	return rv.rn.record(session.Entry{Type: session.RecordReview, Text: text, Review: session.Review{Outcome: string(outcome), Path: path, Focus: rv.focus}})
}

func (rv *reviewRun) adjudicate(change domain.ReviewChange, findings []domain.ReviewFinding, judged map[int]domain.Adjudication) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	serious := map[int]int{}
	for i, f := range findings {
		if !f.Serious() {
			continue
		}
		if rv.ctx.Err() != nil {
			judged[i] = domain.Adjudication{Missing: domain.NotAdjudicated}
			continue
		}
		serious[i] = rv.addRow(domain.AdjudicatorRow, "adjudicator: "+domain.OneLine(f.Title))
		if len(serious) > 1 {
			rv.update(serious[i], func(row *domain.ReviewRow) { row.Doing = domain.DoingWaiting })
		}
	}
	begun := make(chan struct{})
	turn := agentTurn{begun: sync.OnceFunc(func() { close(begun) })}
	for i, f := range findings {
		id, ok := serious[i]
		if !ok {
			continue
		}
		mine := turn
		turn = agentTurn{after: begun}
		wg.Go(func() {
			if mine.begun != nil {
				defer mine.begun()
			}
			res := rv.guardedAgent(id, "adjudicator", domain.AdjudicatorSystem(rv.rn.deps.ReviewPrompts.Adjudicator), domain.AdjudicatorBrief(change, f, time.Now()), nil, mine)
			a := domain.Adjudication{}
			rv.finishAgent(id, res, func(row *domain.ReviewRow) {
				a.Verdict, a.Fix = domain.AdjudicatorVerdict(res.text)
				row.Verdict = a.Verdict
			})
			row := rv.row(id)
			switch row.State {
			case domain.RowStopped:
				a.Missing = row.Result()
			case domain.RowFailed:
				a.Missing = "it failed: " + row.Why
			}
			mu.Lock()
			judged[i] = a
			mu.Unlock()
		})
	}
	wg.Wait()
}

type rowSink struct {
	rv       *reviewRun
	id       int
	findings *findingsIntake
	answer   string
	typing   bool
}

func (s *rowSink) Emit(ev domain.Event) error {
	switch ev.Kind {
	case domain.EventUsage:
		s.rv.usage(s.id, ev.Usage)
	case domain.EventActionRequested:
		s.typing = false
		asking := "asking to " + reviewRequest(ev.Action)
		s.rv.update(s.id, func(row *domain.ReviewRow) { row.Doing, row.Asking = asking, true })
	case domain.EventDecision:
		s.decided(ev.Action, ev.Decision)
	case domain.EventActionResult:
		s.settled(domain.DoingThinking)
	case domain.EventTextDelta:
		if !s.typing && ev.Text != "" {
			s.typing = true
			s.settled(domain.DoingWriting)
		}
	case domain.EventAssistantText:
		s.answer = s.findings.report(s.answer, ev.Text)
	case domain.EventWaiting:
		s.rv.waiting(s.id, ev.Wait)
	}
	return nil
}

func (s *rowSink) decided(a permission.Action, d permission.Decision) {
	if d.Source == permission.SourceNoChannel {
		s.rv.refuse(reviewCall(a))
	}
	switch {
	case d.Allowed:
		if a.Kind == permission.ActionCommand {
			s.rv.rn.reviewRan.Store(true)
		}
		s.settled(reviewDoing(a))
	case d.Source != permission.SourceCancelled:
		text := "asked to " + reviewRequest(a) + ": denied (" + string(d.Source) + ")"
		if d.Detail != "" {
			text += ": " + d.Detail
		}
		s.settled(text)
	}
}

func (s *rowSink) settled(doing string) {
	s.rv.update(s.id, func(row *domain.ReviewRow) { row.Doing, row.Asking = doing, false })
}

func reviewRequest(a permission.Action) string {
	switch a.Kind {
	case permission.ActionRead:
		return "read " + a.Read.Shown
	case permission.ActionSearch:
		return "search " + a.Search.Describe(a.Read.Shown)
	case permission.ActionCommand:
		return "run " + a.Command
	}
	return "use " + a.Tool
}

func reviewCall(a permission.Action) string {
	if a.Kind == permission.ActionCommand {
		return a.Command
	}
	return reviewDoing(a)
}

func reviewDoing(a permission.Action) string {
	switch a.Kind {
	case permission.ActionRead:
		return "reading " + a.Read.Shown
	case permission.ActionSearch:
		return "searching " + a.Search.Describe(a.Read.Shown)
	case permission.ActionCommand:
		return "running " + a.Command
	}
	return "using " + a.Tool
}

type labelledApprover struct {
	inner permissionports.Approver
	label func(*permission.ApprovalRequest)
}

func (a labelledApprover) Decide(ctx context.Context, req permission.ApprovalRequest) (permission.Decision, error) {
	a.label(&req)
	if later := req.Later; later != nil {
		req.Later = func() []permission.ApprovalRequest {
			out := later()
			for i := range out {
				a.label(&out[i])
			}
			return out
		}
	}
	return a.inner.Decide(ctx, req)
}
