package services

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const reviewerName = "adversarial reviewer"

type reviewRun struct {
	*agentPanel
	change domain.ReviewChange
	typed  string
	report *domain.ReviewReport
}

func (r *Runner) Review(ctx context.Context, req domain.ReviewRequest) domain.PanelEnd {
	rn, err := r.newRunAlone(ctx)
	if err != nil {
		return refusedPanel(err)
	}
	defer r.endActiveRun()
	r.mu.Lock()
	req.Typed = domain.HideKeysInProse(req.Typed, r.cfg.HiddenKeys())
	req.Piped = domain.HideKeysInProse(req.Piped, r.cfg.HiddenKeys())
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

func (rn *run) review(req domain.ReviewRequest) (end domain.PanelEnd) {
	started := time.Now()
	root, changes := rn.cfg.SessionRoot, rn.deps.Changes
	target, err := domain.ReadReview(req.Typed, req.Piped, func(path string) bool { return changes.IsFile(root, path) }, func(path string) bool { return changes.IsThere(root, path) })
	var change domain.ReviewChange
	if err == nil {
		target.InsideOnly = rn.readOnlyRun
		change, err = changes.Find(rn.ctx, root, target)
	}
	if err != nil {
		if refusal, ok := errors.AsType[*domain.ReviewRefusal](err); ok {
			return refusedPanel(refusal)
		}
		if rn.ctx.Err() != nil {
			return domain.PanelEnd{RunEnd: domain.CancelledEnd()}
		}
		return domain.PanelEnd{Reason: domain.EndError, Message: changeUnread + err.Error(), Own: []string{changeUnread}}
	}
	change.Content = domain.HideKeysInProse(change.Content, rn.cfg.HiddenKeys())
	savedIn := ""
	if len(change.Content) > domain.ReviewInlineMax {
		if savedIn, err = rn.saveReviewOutput(change.SavedAs(), started, change.Content); err != nil {
			return domain.PanelEnd{Reason: domain.EndError, Message: briefUnsaved + err.Error(), Own: []string{briefUnsaved}}
		}
	}
	instructions := rn.deps.ReviewInstructions.Load(rn.ctx, rn.cfg.SessionRoot, rn.cfg.InstructionsMaxBytes)
	for _, notice := range instructions.Notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return domain.PanelEnd{RunEnd: outputError(err)}
		}
	}
	brief := domain.ReviewBrief{Change: change, Prompts: req.Prompts, Focus: target.Focus, SavedIn: savedIn, Now: started}.Text()
	ctx, cancel := context.WithCancel(rn.ctx)
	defer cancel()
	p := rn.newPanel(ctx, cancel, domain.PanelProgress{Started: started, Review: domain.ReviewProgress{What: change.What(), Base: baseName(change)}})
	p.helper = helperRun{tools: rn.deps.ReviewTools, instructions: rn.deps.ReviewInstructions, loaded: instructions}
	p.calls = "review-"
	access := permission.ReviewRunsCommands
	if rn.readOnlyRun {
		access = permission.ReviewReadsOnly
	}
	p.label = func(req *permission.ApprovalRequest) { req.Review = access }
	p.commandRan = func() { rn.reviewRan.Store(true) }
	rv := &reviewRun{agentPanel: p, change: change, typed: strings.TrimSpace(req.Typed + "\n\n" + req.Piped)}
	rn.setReview(rv)
	defer rn.setReview(nil)
	defer func() { rv.tally(&end) }()

	if err := rn.reviewNotices(change, target.Focus); err != nil {
		return domain.PanelEnd{RunEnd: outputError(err)}
	}

	id := rv.addRow(domain.ReviewerRow, reviewerName)
	intake := &findingsIntake{tool: rn.deps.FindingsTool}
	res := rv.guardedAgent(id, domain.ReviewerSystem(rn.deps.ReviewPrompts.Reviewer), brief, intake, agentTurn{})
	res.text = intake.ownText(res.text)
	rv.finishAgent(id, res, func(row *domain.PanelRow) {
		switch {
		case intake.received:
			row.Findings = len(intake.findings.Findings)
		case strings.TrimSpace(res.text) == "":
			row.State, row.Why = domain.RowFailed, "it ended without a report"
		}
	})
	row := rv.row(id)
	report := &domain.ReviewReport{Change: change, Focus: target.Focus, Now: started, Judged: map[int]domain.Adjudication{}}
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
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: locationsUnchecked + err.Error(), Own: []string{locationsUnchecked}}); err != nil {
			return domain.PanelEnd{RunEnd: outputError(err)}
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

const (
	changeUnread       = "`/review` couldn't read the change: "
	briefUnsaved       = "`/review` couldn't save what the reviewer gets: "
	locationsUnchecked = "`/review` couldn't check that the findings' locations exist: "
)

func (rn *run) reviewNotices(change domain.ReviewChange, focus string) error {
	notices := domain.Notices([]string{domain.ReviewStart(change, rn.readOnlyRun)}, domain.ReviewStarts)
	if left := change.LeftOut(rn.deps.Sanitizer.RevealLine); left != "" {
		notices = append(notices, domain.Notice{Text: "left out of the diff the reviewer gets: " + left + "."})
	}
	if domain.NamesOtherChange(focus) {
		notices = append(notices, domain.Notice{Text: domain.ReviewFocusNotice(change, focus), Own: []string{domain.ReviewOpensNoOther}})
	}
	for _, notice := range notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice.Text, Own: notice.Own}); err != nil {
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

func (rv *reviewRun) interrupted() (domain.PanelEnd, bool) {
	rv.mu.Lock()
	err, limit := rv.err, rv.limit
	rv.mu.Unlock()
	switch {
	case err != nil:
		return domain.PanelEnd{Reason: domain.EndError, Message: err.Error(), Own: conversation.OwnWords(err)}, true
	case limit != domain.LimitNone:
		return rv.halt(domain.PanelAtLimit, rv.rn.limitEnd(limit)), true
	case rv.rn.ctx.Err() != nil:
		return rv.halt(domain.PanelStopped, domain.CancelledEnd()), true
	}
	return domain.PanelEnd{}, false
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

func (rv *reviewRun) halt(outcome domain.PanelOutcome, end domain.RunEnd) domain.PanelEnd {
	path := ""
	if rv.report != nil {
		rv.report.Refused = rv.refused()
		sanitizer := rv.rn.deps.Sanitizer
		heading := "# Review stopped by you\n"
		if outcome == domain.PanelAtLimit {
			heading = "# Review stopped at the run's spending limit\n"
		}
		p, err := rv.save(heading + rv.change.LeftOutLine(sanitizer.RevealLine) + sanitizer.Prose(domain.ReviewRowsList(rv.rows())+rv.report.Body(sanitizer.RevealLine)+rv.appendix()))
		if err != nil {
			return domain.PanelEnd{Reason: domain.EndError, Message: "saving what the review had found: " + err.Error()}
		}
		path = p
	}
	why := "stopped by you"
	if outcome == domain.PanelAtLimit {
		why = strings.TrimPrefix(end.Message, "the run ")
	}
	summary := domain.ReviewStoppedSummary(why, rv.report != nil)
	rv.mu.Lock()
	rv.progress.Outcome, rv.progress.Summary, rv.progress.Review.Path = outcome, summary, path
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	if err := rv.record("", outcome, path); err != nil {
		return domain.PanelEnd{RunEnd: journalEnd(err)}
	}
	rv.emit(snap)
	return domain.PanelEnd{RunEnd: end}
}

func (rv *reviewRun) failed(why string, reviewer domain.RunEnd) domain.PanelEnd {
	end := domain.RunEnd{Reason: domain.EndError, Message: "the " + reviewerName + " failed: " + why, Own: reviewer.Own}
	rv.mu.Lock()
	rv.progress.Outcome, rv.progress.Summary = domain.PanelFailed, "review failed: "+end.Message
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	if err := rv.record("", domain.PanelFailed, ""); err != nil {
		return domain.PanelEnd{RunEnd: journalEnd(err)}
	}
	rv.emit(snap)
	short := domain.ReviewShortfall{}
	switch reviewer.Reason {
	case domain.EndRefused, domain.EndContextLimit, domain.EndLimit:
		short = domain.ReviewShortfall{Reason: reviewer.Reason, Limit: reviewer.Limit, Why: end.Message}
	}
	return domain.PanelEnd{RunEnd: end, Review: domain.ReviewResult{Shortfall: short}}
}

func (rv *reviewRun) save(text string) (string, error) {
	w, path, err := rv.rn.deps.Reviews.CreateReview(rv.rn.cfg.SessionID)
	if err != nil {
		return "", err
	}
	_, werr := w.Write([]byte(text))
	return path, errors.Join(werr, w.Close())
}

func (rv *reviewRun) finish(reviewer domain.RunEnd) domain.PanelEnd {
	rn, report := rv.rn, rv.report
	w, path, err := rn.deps.Reviews.CreateReview(rn.cfg.SessionID)
	if err != nil {
		return domain.PanelEnd{Reason: domain.EndError, Message: "saving the review: " + err.Error()}
	}
	report.Path, report.Refused = path, rv.refused()
	serious, _ := report.Serious()
	sanitizer := rn.deps.Sanitizer
	text := sanitizer.Prose(report.Text(sanitizer.RevealLine))
	full := text + sanitizer.Prose(rv.appendix())
	_, werr := w.Write([]byte(full))
	if err := errors.Join(werr, w.Close()); err != nil {
		return domain.PanelEnd{Reason: domain.EndError, Message: "saving the review: " + err.Error()}
	}
	copyPath, err := rn.saveReviewOutput("review", rv.progress.Started, full)
	if err != nil {
		return domain.PanelEnd{Reason: domain.EndError, Message: "saving the review's copy for the model: " + err.Error()}
	}
	if err := rv.record(text, domain.PanelFinished, path); err != nil {
		return domain.PanelEnd{RunEnd: journalEnd(err)}
	}
	rn.attachReview(domain.ReviewAttachment(text, copyPath))
	rv.mu.Lock()
	cost := rn.budget.Spent()
	rv.progress.Outcome, rv.progress.Report, rv.progress.Review.Path = domain.PanelFinished, text, path
	rv.progress.Review.Partial, rv.progress.Review.Serious = report.NoList != "", serious
	rv.progress.Summary = report.Summary(time.Since(rv.progress.Started), cost)
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	rv.emit(snap)
	if end, over := rv.interrupted(); over && end.Reason == domain.EndError {
		return end
	}
	return domain.PanelEnd{Reason: domain.EndFinished, Review: domain.ReviewResult{Shortfall: shortfall(report, reviewer), Serious: serious}}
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

func (rv *reviewRun) record(text string, outcome domain.PanelOutcome, path string) error {
	return rv.rn.record(session.Entry{Type: session.RecordReview, Text: text, Review: session.Review{Outcome: string(outcome), Path: path, Focus: rv.typed}})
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
			rv.update(serious[i], func(row *domain.PanelRow) { row.Doing = domain.DoingWaiting })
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
			res := rv.guardedAgent(id, domain.AdjudicatorSystem(rv.rn.deps.ReviewPrompts.Adjudicator), domain.AdjudicatorBrief(change, f, time.Now()), nil, mine)
			a := domain.Adjudication{}
			rv.finishAgent(id, res, func(row *domain.PanelRow) {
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
