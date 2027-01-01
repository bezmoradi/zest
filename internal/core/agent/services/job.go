package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const closingWait = 5 * time.Second

var (
	_ ports.BuilderAside = (*Runner)(nil)

	errNoReport     = errors.New("no builder's report waits")
	errBuilderWorks = conversation.OwnErrorf("the builder is at work, and this needs files that stand still; wait for it to end, or stop it")
)

type work struct {
	budget   *domain.Budget
	repeats  *domain.RepeatWatch
	sentBack int
	builds   int
	past     *task
}

type job struct {
	run         *run
	callID      string
	input       []byte
	action      permission.Action
	builder     *builder
	start       builderStart
	handoff     *handoff
	corrections *corrections
	progress    *progress
	since       string
	noChannel   int
	unasked     []domain.Unasked
	checks      *passedChecks
	limit       domain.LimitKind
	result      domain.BuildResult
	delivery    string

	stop    context.CancelFunc
	began   chan struct{}
	done    chan struct{}
	closing sync.Mutex

	ended    bool
	stopping bool
	leaving  bool
}

func (rn *run) newJob(callID string, input []byte, a permission.Action) (*job, error) {
	b, start, err := rn.builderFor(callID, a.Fresh)
	if err != nil {
		return nil, err
	}
	j := &job{run: rn, callID: callID, input: input, action: a, builder: b, start: start}
	j.handoff = &handoff{tasks: a.Handoff.List(), snapshot: func() string { return j.run.projectNow(j.run.ctx, snapshotAfterChecks) }}
	return j, nil
}

func (rn *run) build(ctx context.Context, callID string, input []byte, a permission.Action) domain.BuildResult {
	j, err := rn.newJob(callID, input, a)
	if err != nil {
		return domain.BuildResult{End: domain.RunEnd{Reason: domain.EndError, Message: err.Error(), Own: conversation.OwnWords(err)}}
	}
	if rn.cfg.BuildsAside {
		return rn.buildAside(ctx, j)
	}
	j.builder.start(callID, rn, j)
	result := j.work(ctx)
	j.builder.runner.endActiveRun()
	rn.noChannel += j.noChannel
	rn.unasked = domain.MergeUnasked(rn.unasked, j.unasked)
	if j.checks != nil {
		rn.builderChecks = j.checks
	}
	rn.builderLimit = j.limit
	return result
}

func (rn *run) buildAside(ctx context.Context, j *job) domain.BuildResult {
	aside, stop := context.WithCancel(context.WithoutCancel(rn.ctx))
	j.run = &run{Runner: rn.Runner, ctx: context.WithoutCancel(rn.ctx), id: rn.id, work: rn.work, task: rn.task, prompt: rn.prompt}
	j.stop, j.began, j.done = stop, make(chan struct{}), make(chan struct{})
	j.corrections = &corrections{}
	j.progress = newProgress()
	if rn.task != nil {
		j.since = rn.task.before
	}
	rn.task = nil
	rn.builds++
	j.builder.start(j.callID, rn, j)
	rn.setJob(j)
	go j.aside(aside)
	select {
	case <-j.began:
	case <-j.done:
	case <-ctx.Done():
	}
	return domain.BuildResult{Started: true}
}

func (j *job) work(ctx context.Context) domain.BuildResult {
	before := j.run.projectNow(ctx, snapshotBeforeBuild)
	b, h := j.builder, j.handoff
	prompt := domain.Prompt{Text: domain.BuilderHandoff(j.action.Task, h.tasks)}
	switch j.start {
	case startAfterContextLimit:
		prompt.Note = domain.BuilderFreshNote
	case startRestarted:
		prompt.Note = domain.BuilderRestartNote
	case startAfterCrash:
		prompt.Note = domain.BuilderCrashNote
	case startKept, startNew:
	}
	end := j.runBuilder(ctx, prompt)
	for end.Reason == domain.EndFinished {
		if late := j.corrections.take(); len(late) > 0 {
			h.corrected()
			if err := j.tellRead(late); err != nil {
				end = outputError(err)
				break
			}
			end = j.runBuilder(ctx, domain.Prompt{Text: correctionText(late)})
			continue
		}
		if ask := h.missing(); ask != "" {
			end = j.runBuilder(ctx, domain.Prompt{Text: ask, FromZest: true})
			continue
		}
		if j.corrections.closeIfRead() {
			break
		}
	}
	j.checks = h.checks
	if b.sink.err != nil && end.Reason != domain.EndCancelled {
		end = outputError(b.sink.err)
	}
	result := domain.BuildResult{Answer: b.sink.answer, End: end, Calls: b.sink.calls, Fresh: j.start == startAfterContextLimit, Handoff: h.result(), NoDiff: j.run.deps.Snapshots == nil, Corrections: j.corrections.close()}
	rn := j.run
	rn.noteBuildChanges(&result.Handoff.BuildChanges, before)
	rn.trace(buildReportKind, "call_id", j.callID, "tasks", len(result.Handoff.Tasks), "outcome", result.Handoff.Outcome(), "received", result.Handoff.Report != nil, "sent_back", result.Handoff.SentBack, "unchanged", result.Handoff.Unchanged, "changed_files", result.Handoff.ChangedCount, "edited_outside", len(result.Handoff.EditedOutside), "calls_after_report", result.Handoff.CallsAfterReport)
	switch end.Reason {
	case domain.EndContextLimit:
		rn.dropBuilder(startAfterContextLimit)
	case domain.EndLimit:
		j.limit = end.Limit
	}
	return result
}

func (j *job) begun() {
	if j.began == nil {
		return
	}
	select {
	case <-j.began:
	default:
		close(j.began)
	}
}

func (j *job) runBuilder(ctx context.Context, prompt domain.Prompt) domain.RunEnd {
	end := j.builder.runner.Run(ctx, prompt)
	if model := j.run.cfg.BuilderModel; end.ModelNotFound && model != "" {
		end.Message += fmt.Sprintf("; the builder's model is %s, from builder.model in the config file", model)
	}
	j.noChannel += end.NoChannelDenials
	j.unasked = domain.MergeUnasked(j.unasked, end.Unasked)
	return end
}

func (j *job) tellRead(texts []string) error {
	for _, text := range texts {
		if err := j.builder.sink.Emit(domain.Event{Kind: domain.EventCorrection, Text: text}); err != nil {
			return err
		}
	}
	return nil
}

func (j *job) aside(ctx context.Context) {
	defer close(j.done)
	defer j.stop()
	j.result = j.guarded(ctx)
	j.builder.runner.endActiveRun()
	j.finish()
}

func (j *job) guarded(ctx context.Context) (result domain.BuildResult) {
	defer func() {
		if crash := recover(); crash != nil {
			j.run.dropBuilder(startAfterCrash)
			end := domain.RunEnd{Reason: domain.EndError, Message: fmt.Sprintf("%s: %v", domain.BuilderCrashed, crash)}
			result = domain.BuildResult{End: end, Handoff: j.handoff.result(), Corrections: j.corrections.close()}
		}
	}()
	return j.work(ctx)
}

func (j *job) finish() {
	rn := j.run
	r := rn.Runner
	j.delivery = domain.HideKeysInProse(rn.deps.Sanitizer.Sanitize(domain.BuildDelivery(j.result)), rn.cfg.HiddenKeys())
	r.mu.Lock()
	leaving := j.leaving
	r.mu.Unlock()
	var unsaved error
	if !leaving {
		report := j.result.Handoff
		unsaved = rn.recordSync(session.Entry{Type: session.RecordBuildEnded, CallID: j.callID, Text: j.delivery, Corrections: correctionRecords(j.result.Corrections), Result: session.Result{Status: session.ResultCompleted, IsError: j.result.Failed(), Report: recordedReport(&report)}})
	}
	j.progress.end(j.result.End)
	r.mu.Lock()
	j.ended = true
	idle := r.activeRun == ""
	r.mu.Unlock()
	if unsaved != nil {
		j.notice(unsaved.Error())
	}
	j.emit(domain.Event{Kind: domain.EventBuildEnded, CallID: j.callID, Build: j.result, Work: j.look()})
	if idle {
		j.closeTask()
	}
}

func correctionRecords(sent []domain.Correction) []session.Correction {
	out := make([]session.Correction, 0, len(sent))
	for _, c := range sent {
		out = append(out, session.Correction{Text: c.Text, Read: c.State == domain.CorrectionRead})
	}
	return out
}

func (j *job) notice(text string) {
	j.emit(domain.Event{Kind: domain.EventNotice, Text: text, Own: undoHints})
}

func (j *job) emit(ev domain.Event) {
	if err := j.run.emit(ev); err != nil {
		j.run.trace("build_unshown", "call_id", j.callID, "error", err.Error())
	}
}

func (j *job) closeTask() {
	j.closing.Lock()
	defer j.closing.Unlock()
	if j.run == nil || j.run.task == nil {
		return
	}
	t := j.run.task
	t.changing = true
	if end := j.run.finishTask(domain.RunEnd{}); end.Message != "" {
		j.notice(end.Message)
	}
	t.id = j.run.taskID()
	j.run.past, j.run.task = t, nil
}

func (r *Runner) setJob(j *job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.job = j
}

func (r *Runner) hasJob() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.job != nil
}

func (r *Runner) builderWorks() bool {
	return r.job != nil && !r.job.ended
}

func (r *Runner) busy() bool {
	return r.activeRun != "" || r.builderWorks()
}

func (r *Runner) newRunAlone(ctx context.Context) (*run, error) {
	rn, err := r.newRun(ctx)
	if err != nil || !r.BuilderWork().AtWork() {
		return rn, err
	}
	r.endActiveRun()
	return nil, errBuilderWorks
}

func (r *Runner) settleJob() {
	r.mu.Lock()
	j := r.job
	ended := j != nil && j.ended
	r.mu.Unlock()
	if ended {
		j.closeTask()
	}
}

func (rn *run) refusesBuild() (domain.RejectedError, error) {
	if !rn.cfg.BuildsAside {
		return domain.RejectedError{}, nil
	}
	rn.mu.Lock()
	j := rn.job
	ended := j != nil && j.ended
	rn.mu.Unlock()
	switch {
	case ended:
		return domain.RejectedError{Text: domain.BuilderReportWaits, Lasting: true}, nil
	case j != nil:
		return domain.RejectedError{Text: domain.BuilderStillWorks, Lasting: true}, nil
	case rn.builds < domain.MaxBuildsPerMessage:
		return domain.RejectedError{}, nil
	}
	err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: domain.TooManyBuildsTold})
	return domain.RejectedError{Text: domain.TooManyBuilds, Lasting: true}, err
}

func (rn *run) deliverReport() (domain.RunEnd, bool) {
	rn.settleJob()
	rn.mu.Lock()
	j := rn.job
	if j == nil || !j.ended {
		rn.mu.Unlock()
		return domain.RunEnd{}, true
	}
	rn.job = nil
	rn.mu.Unlock()
	if err := rn.record(session.Entry{Type: session.RecordUserMessage, Text: j.delivery, FromZest: true, Delivers: j.callID}); err != nil {
		return journalEnd(err), false
	}
	rn.sayFrom(conversation.SpeakerZest, j.delivery)
	rn.worked.Store(true)
	rn.delivered = &session.PendingBuild{CallID: j.callID, Before: j.since}
	rn.noChannel += j.noChannel
	rn.unasked = domain.MergeUnasked(rn.unasked, j.unasked)
	rn.builderChecks = j.checks
	if j.run != nil && j.run.work == rn.work {
		rn.repeats.Record(domain.BuildTool, j.input, domain.Outcome{Content: j.result.Text(), IsError: j.result.Failed()})
	}
	return domain.RunEnd{}, true
}

func (r *Runner) Report(ctx context.Context) domain.RunEnd {
	r.mu.Lock()
	j := r.job
	waits := j != nil && j.ended && j.run != nil
	r.mu.Unlock()
	if !waits {
		return refusedEnd(errNoReport)
	}
	if why := r.ReportRefusal(); why != "" {
		return refusedEnd(errors.New(why))
	}
	rn, err := r.newRun(ctx)
	if err != nil {
		return refusedEnd(err)
	}
	rn.work, rn.prompt = j.run.work, j.run.prompt
	r.countFor(rn.budget)
	return r.runClaimed(rn, func(rn *run) domain.RunEnd {
		if end, ok := rn.deliverReport(); !ok {
			return end
		}
		return rn.turns()
	})
}

func (r *Runner) ReportRefusal() string {
	r.mu.Lock()
	j, held, noLongerFits := r.job, r.held, r.noLongerFits
	ended := j != nil && j.ended
	r.mu.Unlock()
	switch {
	case !ended:
		return ""
	case held, j.run == nil, j.limit != domain.LimitNone:
		return domain.ReportWaits
	case noLongerFits:
		return domain.ReportNoLongerFit
	}
	return j.run.budget.ReportRefusal()
}

func (r *Runner) hold(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.held = on
}

func (r *Runner) StopBuilder() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.builderWorks() {
		return false
	}
	r.job.stopping, r.held = true, true
	r.job.stop()
	return true
}

func (r *Runner) leaveBuilder() {
	r.mu.Lock()
	j := r.job
	if r.builderWorks() {
		j.leaving = true
		j.stop()
	}
	r.mu.Unlock()
	if j == nil || j.done == nil {
		return
	}
	select {
	case <-j.done:
	case <-time.After(closingWait):
	}
}

func (r *Runner) BuilderWork() domain.BuilderWork {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.job == nil {
		return domain.BuilderWork{}
	}
	return r.job.look()
}

func (j *job) look() domain.BuilderWork {
	if j.run == nil {
		return domain.BuilderWork{CallID: j.callID, Ended: true, Restored: true}
	}
	w := j.progress.look()
	w.CallID, w.Stopping, w.Corrections = j.callID, j.stopping, j.corrections.waiting()
	return w
}

func (rn *run) builderNote() string {
	if w := rn.BuilderWork(); w.AtWork() {
		return w.Note()
	}
	return ""
}

func (rn *run) correct(text string) string {
	rn.mu.Lock()
	j := rn.job
	rn.mu.Unlock()
	switch {
	case j == nil:
		return domain.NoBuilderAtWork
	case j.run == nil || !j.corrections.add(domain.HideKeysInProse(text, rn.cfg.HiddenKeys())):
		return domain.CorrectionLate
	}
	j.builder.runner.wakeSteered()
	return domain.CorrectionWaiting
}

func restoredJob(p *session.PendingBuild) *job {
	if p == nil {
		return nil
	}
	j := &job{callID: p.CallID, delivery: p.Text, since: p.Before, ended: true}
	if j.delivery == "" {
		j.delivery = domain.StoppedBuildDelivery()
	}
	return j
}
