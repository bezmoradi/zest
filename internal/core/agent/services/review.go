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
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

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

	emitMu  sync.Mutex
	emitted int
}

func (r *Runner) Review(ctx context.Context, req domain.ReviewRequest) domain.ReviewEnd {
	if r.deps.Changes == nil || r.deps.ReviewTools == nil || r.deps.Reviews == nil || r.deps.MergeTool == nil || r.deps.ReviewInstructions == nil || len(r.deps.ReviewPrompts) == 0 {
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

func (rn *run) review(req domain.ReviewRequest) domain.ReviewEnd {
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
	reviewers, skipped := domain.SelectReviewers(rn.deps.ReviewPrompts, change)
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

	if err := rn.reviewNotices(change, reviewers, req.Focus); err != nil {
		return domain.ReviewEnd{RunEnd: outputError(err)}
	}

	var wg sync.WaitGroup
	ids := make([]int, len(reviewers))
	for i, p := range reviewers {
		ids[i] = rv.addRow(domain.ReviewerRow, p.Name)
	}
	for i, p := range reviewers {
		wg.Go(func() {
			system := domain.ReviewerSystem(p.Name, p.Prompt)
			rv.finishAgent(ids[i], rv.guardedAgent(ids[i], p.Name+" reviewer", system, brief))
		})
	}
	wg.Wait()
	if end, over := rv.interrupted(); over {
		return end
	}

	var reports []domain.NamedReport
	for _, id := range ids {
		if row := rv.row(id); row.State == domain.RowDone && row.Findings != 0 {
			reports = append(reports, domain.NamedReport{Name: row.Name, Text: rv.text(id)})
		}
	}
	if rv.allFailed(ids) {
		return rv.failed(ids)
	}
	if rv.noneFinished(ids) {
		return rv.halt(domain.ReviewStopped, domain.CancelledEnd())
	}
	report := domain.ReviewReport{Change: change, Focus: req.Focus, Skipped: skipped, Judged: map[int]domain.Adjudication{}}
	if len(reports) > 0 {
		merged, failure := rv.merge(reports)
		if end, over := rv.interrupted(); over {
			return end
		}
		report.Merged, report.MergeFailed = merged, failure
		if failure != "" {
			report.Unmerged = reports
		}
	}
	report.Nowhere, err = rn.deps.Changes.Nowhere(change, rn.cfg.SessionRoot, report.Merged.Findings)
	if err != nil {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: "/review couldn't check that the findings' locations exist: " + err.Error()}); err != nil {
			return domain.ReviewEnd{RunEnd: outputError(err)}
		}
	}
	rv.adjudicate(change, report.Merged.Findings, report.Judged)
	if end, over := rv.interrupted(); over {
		return end
	}
	for _, id := range ids {
		report.Reviewers = append(report.Reviewers, rv.row(id))
	}
	head, changed, err := rn.deps.Changes.Moved(rn.ctx, change)
	report.Changed = changed
	if err != nil {
		report.HeadUnchecked = err.Error()
	} else {
		report.HeadMoved = domain.ReviewHeadMoved(change.Head, head)
	}
	report.Now = started
	return rv.finish(report)
}

func (rn *run) reviewNotices(change domain.ReviewChange, reviewers []domain.ReviewerPrompt, focus string) error {
	notices := []string{domain.ReviewStart(change, reviewers)}
	if left := change.LeftOut(rn.deps.Sanitizer.RevealLine); left != "" {
		notices = append(notices, "left out of the diff the reviewers get: "+left+".")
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
	doing := "thinking"
	if kind == domain.MergeRow {
		doing = "merging the findings"
	}
	rv.progress.Rows = append(rv.progress.Rows, domain.ReviewRow{ID: id, Kind: kind, Name: name, State: domain.RowRunning, Doing: doing, Started: time.Now(), Findings: -1})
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

func (rv *reviewRun) text(id int) string {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	return rv.texts[id]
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
	if row.Finished() || row.Kind == domain.MergeRow {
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
	notice := u.PriceAssumed && !rn.priceNoticeShown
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
	err := rn.emit(domain.Event{Kind: domain.EventUsage, Usage: u, RunCostMicroUSD: total})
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

func (rv *reviewRun) guardedAgent(id int, asker, system, brief string) (res agentResult) {
	defer func() {
		if p := recover(); p != nil {
			res = agentResult{end: domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("it crashed: %v", p)}}
		}
	}()
	return rv.agent(id, asker, system, brief)
}

func (rv *reviewRun) agent(id int, asker, system, brief string) agentResult {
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
	sink := &rowSink{rv: rv, id: id}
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
	})
	end := inner.Run(ctx, domain.Prompt{Text: brief})
	return agentResult{text: sink.answer, end: end, limits: limits}
}

type agentResult struct {
	text   string
	end    domain.RunEnd
	limits domain.Limits
}

func (rv *reviewRun) finishAgent(id int, res agentResult) {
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
			if row.Kind == domain.AdjudicatorRow {
				row.Verdict, _ = domain.AdjudicatorVerdict(res.text)
			} else {
				row.Findings = domain.CountFindings(res.text)
			}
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

func (rv *reviewRun) finishedTexts() []domain.NamedReport {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	var out []domain.NamedReport
	for _, row := range rv.progress.Rows {
		if row.State == domain.RowDone && rv.texts[row.ID] != "" {
			out = append(out, domain.NamedReport{Name: row.Name, Text: rv.texts[row.ID]})
		}
	}
	return out
}

func (rv *reviewRun) rows() []domain.ReviewRow {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	return slices.Clone(rv.progress.Rows)
}

func (rv *reviewRun) halt(outcome domain.ReviewOutcome, end domain.RunEnd) domain.ReviewEnd {
	done := rv.finishedTexts()
	path := ""
	if len(done) > 0 {
		sanitizer := rv.rn.deps.Sanitizer
		heading := "# Review stopped by you\n"
		if outcome == domain.ReviewAtLimit {
			heading = "# Review stopped at the run's spending limit\n"
		}
		p, err := rv.save(heading + rv.change.LeftOutLine(sanitizer.RevealLine) + sanitizer.Prose(domain.ReviewRowsList(rv.rows())+domain.ReviewAppendix(done)))
		if err != nil {
			return domain.ReviewEnd{Reason: domain.EndError, Message: "saving the finished reports: " + err.Error()}
		}
		path = p
	}
	why := "stopped by you"
	if outcome == domain.ReviewAtLimit {
		why = strings.TrimPrefix(end.Message, "the run ")
	}
	summary := domain.ReviewStoppedSummary(why, len(done))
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

func (rv *reviewRun) allFailed(ids []int) bool {
	for _, id := range ids {
		if rv.row(id).State != domain.RowFailed {
			return false
		}
	}
	return len(ids) > 0
}

func (rv *reviewRun) noneFinished(ids []int) bool {
	for _, id := range ids {
		if rv.row(id).State == domain.RowDone {
			return false
		}
	}
	return len(ids) > 0
}

func (rv *reviewRun) failed(ids []int) domain.ReviewEnd {
	why := rv.row(ids[0]).Why
	end := domain.RunEnd{Reason: domain.EndError, Message: "every reviewer failed; the first: " + why}
	rv.mu.Lock()
	rv.progress.Outcome, rv.progress.Summary = domain.ReviewFailed, "review failed: "+end.Message
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	if err := rv.record("", domain.ReviewFailed, ""); err != nil {
		return domain.ReviewEnd{RunEnd: journalEnd(err)}
	}
	rv.emit(snap)
	return domain.ReviewEnd{RunEnd: end}
}

func (rv *reviewRun) save(text string) (string, error) {
	w, path, err := rv.rn.deps.Reviews.CreateReview(rv.rn.cfg.SessionID)
	if err != nil {
		return "", err
	}
	_, werr := w.Write([]byte(text))
	return path, errors.Join(werr, w.Close())
}

func (rv *reviewRun) finish(report domain.ReviewReport) domain.ReviewEnd {
	rn := rv.rn
	w, path, err := rn.deps.Reviews.CreateReview(rn.cfg.SessionID)
	if err != nil {
		return domain.ReviewEnd{Reason: domain.EndError, Message: "saving the review: " + err.Error()}
	}
	report.Path = path
	sanitizer := rn.deps.Sanitizer
	text := sanitizer.Prose(report.Text(sanitizer.RevealLine))
	var all []domain.NamedReport
	rv.mu.Lock()
	for _, row := range rv.progress.Rows {
		if t := rv.texts[row.ID]; t != "" {
			all = append(all, domain.NamedReport{Name: row.Name, Text: t})
		}
	}
	rv.mu.Unlock()
	full := text + sanitizer.Prose(domain.ReviewAppendix(all))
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
	rv.progress.Partial = report.AnyFailed()
	rv.progress.Summary = report.Summary(time.Since(rv.progress.Started), cost)
	snap := rv.snapshotLocked()
	rv.mu.Unlock()
	rv.emit(snap)
	if end, over := rv.interrupted(); over && end.Reason == domain.EndError {
		return end
	}
	return domain.ReviewEnd{Reason: domain.EndFinished}
}

func (rv *reviewRun) record(text string, outcome domain.ReviewOutcome, path string) error {
	return rv.rn.record(session.Entry{Type: session.RecordReview, Text: text, Review: session.Review{Outcome: string(outcome), Path: path, Focus: rv.focus}})
}

const mergeAttempts = 2

func (rv *reviewRun) merge(reports []domain.NamedReport) (domain.MergedFindings, string) {
	rn := rv.rn
	id := rv.addRow(domain.MergeRow, "merge")
	req := conversation.Request{
		Model:           rn.cfg.Model,
		System:          domain.MergeSystem(),
		Tools:           []conversation.ToolSpec{rn.deps.MergeTool.Spec()},
		Messages:        []conversation.Message{conversation.UserMessage(domain.MergeBrief(reports), nil)},
		MaxOutputTokens: rn.maxOutputTokens,
		Trace:           conversation.TraceScope{SessionID: rn.cfg.SessionID, RunID: rn.id, ParentCallID: "review-merge"},
		OnWait:          func(w conversation.Wait) { rv.waiting(id, w) },
	}
	var resp conversation.Response
	var err error
	var merged domain.MergedFindings
	failure := ""
	for attempt := 1; ; attempt++ {
		resp, err = rn.callModel("review_merge", req, func() (conversation.Response, error) {
			return rn.deps.Provider.Stream(rv.ctx, req, func(conversation.TextDelta) {})
		})
		var perr *conversation.ProviderError
		switch {
		case err == nil:
			rv.usage(id, resp.Usage)
		case errors.As(err, &perr) && perr.Usage != (conversation.Usage{}):
			rv.usage(id, perr.Usage)
		}
		retry := false
		switch {
		case rv.ctx.Err() != nil:
			failure = "stopped"
		case err != nil:
			failure = err.Error()
		default:
			merged, failure, retry = mergedFrom(rn.deps.MergeTool, resp)
		}
		if !retry || attempt == mergeAttempts || rv.ctx.Err() != nil {
			break
		}
		rv.update(id, func(row *domain.ReviewRow) { row.Doing = "merging again: its first call wasn't valid" })
		req.Messages = append(slices.Clone(req.Messages), resp.Message, mergeRetry(resp, failure))
	}
	rv.update(id, func(row *domain.ReviewRow) {
		row.Ended, row.Doing = time.Now(), ""
		switch {
		case rv.ctx.Err() != nil:
			row.State = domain.RowStopped
		case failure != "":
			row.State, row.Why = domain.RowFailed, failure
		default:
			row.State, row.Findings = domain.RowDone, len(merged.Findings)
		}
	})
	if failure != "" && rv.ctx.Err() == nil {
		text := "The merge failed: " + domain.OneLine(failure) + "."
		if reply := strings.TrimSpace(resp.Message.Text()); err == nil && reply != "" {
			text += "\n\nIts reply:\n\n" + reply
		}
		rv.mu.Lock()
		rv.texts[id] = text
		rv.mu.Unlock()
	}
	return merged, failure
}

func mergeRetry(resp conversation.Response, failure string) conversation.Message {
	calls := resp.Message.ToolCalls()
	results := make([]conversation.ToolResult, 0, len(calls))
	for _, c := range calls {
		results = append(results, conversation.ToolResult{CallID: c.ID, Content: failure + ". Call merged_findings again with every finding, in exactly the fields its schema lists.", IsError: true})
	}
	return conversation.ToolResults(results)
}

func mergedFrom(tool ports.MergeTool, resp conversation.Response) (domain.MergedFindings, string, bool) {
	calls := resp.Message.ToolCalls()
	i := slices.IndexFunc(calls, func(c conversation.ToolCall) bool { return c.Name == domain.MergedFindingsTool })
	if i < 0 {
		return domain.MergedFindings{}, "the model didn't call merged_findings", false
	}
	merged, err := tool.Decode(calls[i].Input)
	if err == nil {
		merged, err = merged.Checked()
	}
	if err != nil {
		return domain.MergedFindings{}, "the model's merged_findings call wasn't valid: " + err.Error(), true
	}
	return merged, "", false
}

func (rv *reviewRun) adjudicate(change domain.ReviewChange, findings []domain.MergedFinding, judged map[int]domain.Adjudication) {
	prompt := ""
	for _, p := range rv.rn.deps.ReviewPrompts {
		if p.Name == domain.AdjudicatorName {
			prompt = p.Prompt
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	serious := map[int]int{}
	for i, f := range findings {
		if !f.Serious() || rv.ctx.Err() != nil {
			continue
		}
		serious[i] = rv.addRow(domain.AdjudicatorRow, "adjudicator: "+domain.OneLine(f.Title))
	}
	for i, f := range findings {
		id, ok := serious[i]
		if !ok {
			continue
		}
		wg.Go(func() {
			res := rv.guardedAgent(id, "adjudicator", domain.AdjudicatorSystem(prompt), domain.AdjudicatorBrief(change, f, time.Now()))
			rv.finishAgent(id, res)
			row := rv.row(id)
			a := domain.Adjudication{}
			switch row.State {
			case domain.RowDone:
				a.Verdict, a.Fix = domain.AdjudicatorVerdict(res.text)
			case domain.RowStopped:
				a.Missing = "stopped by you"
			default:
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
	rv     *reviewRun
	id     int
	answer string
	typing bool
}

func (s *rowSink) Emit(ev domain.Event) error {
	switch ev.Kind {
	case domain.EventUsage:
		s.rv.usage(s.id, ev.Usage)
	case domain.EventActionRequested:
		s.typing = false
		doing := reviewDoing(ev.Action)
		s.rv.update(s.id, func(row *domain.ReviewRow) { row.Doing = doing })
	case domain.EventDecision:
		if ev.Decision.Allowed && ev.Action.Kind == permission.ActionCommand {
			s.rv.rn.reviewRan.Store(true)
		}
	case domain.EventActionResult:
		s.rv.update(s.id, func(row *domain.ReviewRow) { row.Doing = "thinking" })
	case domain.EventTextDelta:
		if !s.typing && ev.Text != "" {
			s.typing = true
			s.rv.update(s.id, func(row *domain.ReviewRow) { row.Doing = "writing" })
		}
	case domain.EventAssistantText:
		s.answer = ev.Text
	case domain.EventWaiting:
		s.rv.waiting(s.id, ev.Wait)
	}
	return nil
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
