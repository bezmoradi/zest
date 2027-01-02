package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

var (
	_ sessionports.Undoer = (*Runner)(nil)

	ErrUndoBusy     = conversation.OwnErrorf("`/undo` can't run while Zest is working; wait for the run to end, or press Ctrl+C to stop it")
	ErrUndoOff      = conversation.OwnErrorf(noSnapshots + " of your files and `/undo` can't bring any back")
	ErrUndoOutdated = conversation.OwnErrorf("the tasks changed since `/undo` showed its plan; run `/undo` again")
)

const (
	noSnapshots   = "undo.enabled is false, so this session takes no snapshots"
	undoActive    = "undo"
	refusedUndo   = ", so `/undo` can't take back changes there"
	missedUndo    = ", so `/undo` can't take this task back"
	refusedNotice = "the undo snapshots leave out %s, which git refuses to store" + refusedUndo
)

var undoHints = []string{refusedUndo, missedUndo}

func stillRunning(shells map[string]string) string {
	stops := make([]string, 0, len(shells))
	ids := slices.SortedFunc(maps.Values(shells), func(a, b string) int { return cmp.Or(len(a)-len(b), strings.Compare(a, b)) })
	for _, id := range ids {
		if id == "" {
			id = "<id>"
		}
		stops = append(stops, "`/shells stop "+id+"`")
	}
	if len(stops) == 1 {
		return "a command it started is still running in the background; stop it with " + stops[0] + ", or wait for it to end, then run `/undo` again"
	}
	return fmt.Sprintf("%d commands it started are still running in the background; stop them with %s, or wait for them to end, then run `/undo` again", len(stops), strings.Join(stops, " and "))
}

func (r *Runner) stillRunning(taskID string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return stillRunning(r.waiting[taskID])
}

func (r *Runner) UndoOff() error {
	if r.deps.Snapshots == nil {
		return ErrUndoOff
	}
	return nil
}

func (r *Runner) AutopilotWithoutUndo() string {
	return domain.AutopilotWithoutUndo(r.Autopilot(), r.ReadOnly(), r.UndoOff() == nil)
}

func (r *Runner) PlanUndo(ctx context.Context) (session.UndoPlan, error) {
	plan, running, err := r.planOffered(ctx)
	if err != nil {
		return plan, domain.HideKeysInError(err, r.cfg.HiddenKeys())
	}
	if running == nil {
		return plan, nil
	}
	if err := r.besideRunning(ctx, plan, *running); err != nil {
		return session.UndoPlan{}, domain.HideKeysInError(err, r.cfg.HiddenKeys())
	}
	plan.Running = running.Line()
	plan.BesideRunning = true
	return plan, nil
}

func (r *Runner) planOffered(ctx context.Context) (session.UndoPlan, *session.Undoable, error) {
	r.settleJob()
	r.forgetUnchanged()
	var passedOver []string
	for {
		target, running, err := r.undoTarget()
		if nothing, ok := errors.AsType[*session.NothingToUndoError](err); ok {
			names, coverErr := r.notCovered(ctx, time.Time{})
			nothing.NotCovered = names
			err = errors.Join(err, coverErr)
		}
		if err != nil {
			return session.UndoPlan{}, nil, err
		}
		plan, err := r.deps.Snapshots.Plan(ctx, target)
		if plan.RepositoryErr != nil && r.deps.Tracer != nil {
			r.deps.Tracer.Trace("snapshot", repositoryUnread(plan.RepositoryTook, plan.RepositoryErr)...)
		}
		if slow, ok := errors.AsType[*session.TookTooLongError](err); ok {
			return plan, running, conversation.OwnErrorf("planning the undo of the task %s %s, so Zest stopped; nothing was undone. Run `/undo` again", target.Named(), slow.Took())
		}
		if err != nil {
			return plan, running, conversation.OwnErrorf("the undo of the task %s can't be planned: %w; nothing was undone. Put that right, then run `/undo` again; the tasks before it can't be undone until then", target.Named(), err)
		}
		if !plan.Empty() {
			plan.OtherSessions, plan.OtherSessionsErr = r.deps.OtherSessions(target.At, target.Ended)
			plan.PassedOver = passedOver
			return plan, running, nil
		}
		r.markUnchanged(target.ID, plan.AsBefore)
		passedOver = append(passedOver, target.Named())
	}
}

func repositoryUnread(took time.Duration, err error) []any {
	return []any{"of", "the repository's HEAD and index", "ok", false, "duration_ms", took.Milliseconds(), "error", err.Error()}
}

func (r *Runner) forgetUnchanged() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.unchanged, r.asBefore = map[string]bool{}, false
}

func (r *Runner) markUnchanged(id string, asBefore bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.undoable, func(u session.Undoable) bool { return u.ID == id })
	switch {
	case i < 0:
	case r.undoable[i].Tried:
		r.undoable = slices.Delete(r.undoable, i, i+1)
		r.undone = true
	default:
		r.unchanged[id] = true
		r.asBefore = r.asBefore || asBefore
	}
}

func (r *Runner) notCovered(ctx context.Context, since time.Time) ([]string, error) {
	r.mu.Lock()
	tasks := slices.DeleteFunc(slices.Clone(r.undoable), r.changed)
	r.mu.Unlock()
	var found session.UndoneSince
	for _, u := range tasks {
		if len(u.Edited) == 0 || u.At.Before(since) {
			continue
		}
		names, err := r.deps.Snapshots.NotCovered(ctx, u)
		if err != nil {
			return nil, domain.HideKeysInError(conversation.OwnErrorf("finding which edited files `/undo` doesn't cover: %w", err), r.cfg.HiddenKeys())
		}
		found.AddNotCovered(names)
	}
	return found.NotCovered, nil
}

func (r *Runner) besideRunning(ctx context.Context, plan session.UndoPlan, running session.Undoable) error {
	name, err := r.deps.Snapshots.ChangedSince(ctx, running.Before, slices.Concat(plan.Restore, plan.Remove, plan.BringBack, plan.Conflicts))
	if err != nil {
		return notCompared(running, err)
	}
	if name == "" {
		return nil
	}
	return &session.CantUndoError{Target: running, Own: []string{r.stillRunning(running.ID)}, Reason: r.stillRunning(running.ID) + ", and it changed " + domain.HideKeysInProse(name, r.cfg.HiddenKeys()) + ", which the task before it changed too"}
}

func notCompared(running session.Undoable, err error) error {
	return conversation.OwnErrorf("couldn't tell what the task %s, whose command is still running, has changed so far: %w; nothing was undone. Run `/undo` again, or stop the command first", running.Named(), err)
}

func (r *Runner) undoTarget() (session.Undoable, *session.Undoable, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.busy():
		return session.Undoable{}, nil, ErrUndoBusy
	case r.deps.Snapshots == nil:
		return session.Undoable{}, nil, ErrUndoOff
	}
	if r.journalStopped.Load() {
		return session.Undoable{}, nil, conversation.OwnErrorf("the last task may have changed files, but its records couldn't be saved; %w, then `/undo`", r.cfg.resumes())
	}
	if err := r.backgroundErr; err != nil {
		r.backgroundErr = nil
		return session.Undoable{}, nil, err
	}
	i, running := r.undoOffered()
	if i < 0 && running < 0 {
		return session.Undoable{}, nil, &session.NothingToUndoError{Undone: r.undone, PassedOver: r.passed, Ran: len(r.undoable) > 0, AsBefore: r.asBefore, ReviewRan: r.reviewRan.Load()}
	}
	if i < 0 {
		return session.Undoable{}, nil, &session.CantUndoError{Target: r.undoable[running], Reason: stillRunning(r.waiting[r.undoable[running].ID]), Own: []string{stillRunning(r.waiting[r.undoable[running].ID])}}
	}
	target := r.undoable[i]
	if reason := target.Missing(); reason != "" {
		return session.Undoable{}, nil, &session.CantUndoError{Target: target, Reason: reason}
	}
	if running >= 0 {
		bg := r.undoable[running]
		return target, &bg, nil
	}
	return target, nil, nil
}

func (r *Runner) undoOffered() (int, int) {
	last := r.lastUndoable()
	if last < 0 || len(r.waiting[r.undoable[last].ID]) == 0 {
		return last, -1
	}
	for i := last - 1; i >= 0; i-- {
		if r.offerable(r.undoable[i]) {
			if len(r.waiting[r.undoable[i].ID]) > 0 {
				return -1, last
			}
			return i, last
		}
	}
	return -1, last
}

func (r *Runner) Undo(ctx context.Context, plan session.UndoPlan, overwrite bool, tell session.UndoProgress) (session.UndoRecord, error) {
	if err := r.claimUndo(plan.Target.ID); err != nil {
		return session.UndoRecord{}, err
	}
	defer r.endActiveRun()
	began := time.Now()
	rec, err := r.deps.Snapshots.Undo(ctx, plan, overwrite, tell)
	rec.Began = began
	err = domain.HideKeysInError(err, r.cfg.HiddenKeys())
	if !rec.Wrote() && err != nil {
		return rec, err
	}
	if rec.NothingBack() && len(rec.Left) > 0 && !overwrite {
		return rec, &session.LeftAloneError{Uncovered: len(rec.NotCovered) > 0}
	}
	notice := domain.HideKeysInProse(session.UndoNotice(plan.Target, rec), r.cfg.HiddenKeys())
	if jerr := r.deps.Journal.AppendSync(session.Entry{Type: session.RecordUndo, Text: notice, Undo: rec}); jerr != nil {
		return rec, errors.Join(err, &session.UndoNotSavedError{Finished: err == nil && rec.Finished(), Err: r.unsaved(jerr)})
	}
	r.mu.Lock()
	i := slices.IndexFunc(r.undoable, func(u session.Undoable) bool { return u.ID == plan.Target.ID })
	if i >= 0 {
		r.undoable[i].Tried = true
	}
	if rec.Finished() && i >= 0 {
		r.undoable = slices.Delete(r.undoable, i, i+1)
		r.undone = r.undone || !rec.NothingBack()
		r.passed = r.passed || rec.NothingBack()
	}
	r.pendingUndo = session.JoinNotices(r.pendingUndo, notice)
	if r.builder != nil || r.builderResume != nil || r.builderLost != startKept {
		r.builderUndo = session.JoinNotices(r.builderUndo, notice)
	}
	r.mu.Unlock()
	return rec, err
}

func (r *Runner) UndoSince(ctx context.Context, t time.Time) (session.UndoneSince, error) {
	var done session.UndoneSince
	defer r.passOver("")
	for {
		plan, err := r.PlanUndo(ctx)
		cant, blocked := errors.AsType[*session.CantUndoError](err)
		_, nothing := errors.AsType[*session.NothingToUndoError](err)
		if err != nil && !blocked && !nothing {
			if ctx.Err() != nil {
				return done, session.ErrUndoStopped
			}
			return done, err
		}
		if blocked && !cant.Target.At.Before(t) {
			done.Blocked = cant
		}
		if err != nil || plan.Target.At.Before(t) {
			names, err := r.notCovered(ctx, t)
			done.AddNotCovered(names)
			return done, err
		}
		rec, err := r.Undo(ctx, plan, false, nil)
		if len(rec.Changed())+len(rec.Left)+len(rec.Failed)+len(rec.Unchecked)+len(rec.NotCovered) > 0 {
			done.Add(rec)
		}
		switch {
		case leftAlone(err):
			r.passOver(plan.Target.ID)
		case err != nil:
			return done, fmt.Errorf("the undo of the task %s%s: %w", plan.Target.Named(), session.UndoState(err), err)
		case !rec.Finished():
			return done, fmt.Errorf("the undo of the task %s didn't finish", plan.Target.Named())
		}
	}
}

func leftAlone(err error) bool {
	_, ok := errors.AsType[*session.LeftAloneError](err)
	return ok
}

func (r *Runner) passOver(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == "" {
		r.passedOver = nil
		return
	}
	if r.passedOver == nil {
		r.passedOver = map[string]bool{}
	}
	r.passedOver[id] = true
}

func (r *Runner) claimUndo(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy() {
		return ErrUndoBusy
	}
	if i, _ := r.undoOffered(); i < 0 || r.undoable[i].ID != id {
		return ErrUndoOutdated
	}
	r.activeRun = undoActive
	return nil
}

func (r *Runner) lastUndoable() int {
	for i, u := range slices.Backward(r.undoable) {
		if r.offerable(u) {
			return i
		}
	}
	return -1
}

func (r *Runner) offerable(u session.Undoable) bool {
	return !r.passedOver[u.ID] && (r.changed(u) || len(r.waiting[u.ID]) > 0)
}

func (r *Runner) changed(u session.Undoable) bool {
	return u.Changed() && !r.unchanged[u.ID]
}

func (r *Runner) noteSnapshotFailure(err error) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.snapshotFailure == err.Error() {
		return false
	}
	r.snapshotFailure = err.Error()
	return true
}

func (r *Runner) undoNotice() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pendingUndo
}

func (r *Runner) Since(t time.Time) []session.Undoable {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []session.Undoable
	for _, u := range slices.Backward(r.undoable) {
		if u.Changed() && !u.At.Before(t) {
			out = append(out, u)
		}
	}
	return out
}

func (r *Runner) SnapshotOpening(ctx context.Context) {
	if r.deps.Snapshots == nil || r.cfg.ParentCallID != "" {
		return
	}
	done := make(chan struct{})
	ctx, stop := context.WithCancel(ctx)
	r.warm, r.stopWarm = done, stop
	go func() {
		defer close(done)
		started := time.Now()
		_, err := r.deps.Snapshots.Take(ctx)
		if r.deps.Tracer != nil {
			r.deps.Tracer.Trace("snapshot", "of", "the project as the session opened", "ok", err == nil, "duration_ms", since(started))
		}
	}()
}

func (r *Runner) Close() error {
	r.leaveBuilder()
	if r.warm != nil {
		r.stopWarm()
		<-r.warm
	}
	return r.deps.Journal.Close()
}

type task struct {
	id         string
	continues  string
	edited     []string
	prompt     string
	at         time.Time
	before     string
	repository string
	after      string
	checked    string
	failure    string
	recorded   bool
	ran        bool
	changing   bool
}

func (r *Runner) noteEdited(path string) {
	if r.parent != nil {
		r.parent.noteEdited(path)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.edited = append(r.edited, path)
}

func (r *Runner) takeEdited() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	edited := r.edited
	r.edited = nil
	return edited
}

func (rn *run) snapshotsOn() bool {
	return rn.deps.Snapshots != nil && rn.cfg.ParentCallID == ""
}

func (rn *run) changesFiles(a permission.Action) bool {
	return a.Kind == permission.ActionCommand || a.Kind == permission.ActionEdit || a.Kind == permission.ActionBuild || a.Kind == permission.ActionExtension && rn.extensionChangesFiles(a.Extension.Entry) || rn.hasHooks(domain.HookBeforeTool) || rn.hasHooks(domain.HookAfterTool)
}

func (rn *run) extensionChangesFiles(name string) bool {
	return slices.ContainsFunc(rn.cfg.Extensions, func(e domain.ActiveExtension) bool { return e.Name == name && e.ChangesFiles() })
}

func (rn *run) snapshotBeforeExtension(e domain.ActiveExtension) error {
	if !rn.snapshotsOn() || !e.ChangesFiles() {
		return nil
	}
	notice, err := rn.startTask()
	if err != nil {
		return &outputFailure{err}
	}
	if notice != "" {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice, Own: undoHints}); err != nil {
			return &outputFailure{err}
		}
	}
	return rn.recordTaskBefore(true)
}

func (rn *run) hasHooks(event domain.HookEvent) bool {
	return slices.ContainsFunc(rn.cfg.Hooks, func(h domain.Hook) bool { return h.Event == event })
}

func (rn *run) startTask() (string, error) {
	if rn.task != nil || rn.hasJob() || rn.reopenTask() {
		return "", nil
	}
	if err := rn.awaitFirstSnapshot(); err != nil || rn.ctx.Err() != nil {
		return "", err
	}
	rn.task = &task{prompt: rn.prompt, at: time.Now()}
	rn.takeEdited()
	return rn.takeBefore(), nil
}

func (rn *run) taskID() string {
	return cmp.Or(rn.task.continues, rn.id)
}

func (rn *run) reopenTask() bool {
	past := rn.past
	if past == nil {
		return false
	}
	rn.past = nil
	rn.mu.Lock()
	defer rn.mu.Unlock()
	i := slices.IndexFunc(rn.undoable, func(u session.Undoable) bool { return u.ID == past.id && !u.Tried })
	if i < 0 {
		return false
	}
	t := *past
	t.continues, t.edited, t.recorded = past.id, rn.undoable[i].Edited, false
	rn.undoable = slices.Delete(rn.undoable, i, i+1)
	rn.task = &t
	return true
}

func (rn *run) awaitFirstSnapshot() error {
	if rn.warm == nil {
		return nil
	}
	select {
	case <-rn.warm:
		return nil
	default:
	}
	if err := rn.emit(domain.Event{Kind: domain.EventFirstSnapshotAwaited}); err != nil {
		return err
	}
	select {
	case <-rn.warm:
	case <-rn.ctx.Done():
	}
	return rn.emit(domain.Event{Kind: domain.EventFirstSnapshotTaken})
}

func (rn *run) takeBefore() string {
	var wg sync.WaitGroup
	wg.Go(func() {
		started := time.Now()
		repository, err := rn.deps.Snapshots.Repository(rn.ctx)
		if err != nil {
			rn.trace("snapshot", repositoryUnread(time.Since(started), err)...)
			repository = session.RepositoryUnknown
		}
		rn.task.repository = repository
	})
	before, notice := rn.takeSnapshot(rn.ctx, "before this task")
	wg.Wait()
	rn.task.before = before
	return notice
}

func (rn *run) takeSnapshot(ctx context.Context, when string) (string, string) {
	started := time.Now()
	id, err := rn.deps.Snapshots.Take(ctx)
	err = domain.HideKeysInError(err, rn.cfg.HiddenKeys())
	rn.trace("snapshot", "of", when, "ok", err == nil, "duration_ms", since(started))
	if err != nil && rn.task != nil {
		rn.task.failure = err.Error()
	}
	if err == nil || ctx.Err() != nil || !rn.noteSnapshotFailure(err) {
		return id, ""
	}
	return "", fmt.Sprintf("couldn't take a snapshot of the project %s (%v)"+missedUndo, when, err)
}

func (rn *run) retakeBefore() error {
	if rn.task == nil || rn.task.recorded || rn.task.before == "" {
		return nil
	}
	notice := rn.takeBefore()
	if notice == "" {
		return nil
	}
	return rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice, Own: undoHints})
}

func (rn *run) recordTaskBefore(ran bool) error {
	t := rn.task
	if t == nil {
		return nil
	}
	if ran {
		t.ran = true
		t.changing = true
	}
	if t.recorded {
		return nil
	}
	t.recorded, t.at = true, time.Now()
	return rn.record(session.Entry{Type: session.RecordSnapshotBefore, Text: t.prompt, Snapshot: t.before, Repository: t.repository, NothingRan: !t.ran, Continues: t.continues})
}

func (rn *run) snapshotAfterCalls() {
	t := rn.task
	if t == nil || t.before == "" || !t.changing {
		return
	}
	started := time.Now()
	id, err := rn.deps.Snapshots.Take(rn.ctx)
	rn.trace("snapshot", "of", "the project after these calls", "ok", err == nil, "duration_ms", since(started))
	if err != nil {
		return
	}
	t.after, t.changing = id, false
}

func (rn *run) finishTask(end domain.RunEnd) domain.RunEnd {
	t := rn.task
	if t == nil {
		return end
	}
	failed := func(err error) domain.RunEnd {
		if end.Reason == domain.EndCancelled || end.Reason == domain.EndError {
			return alsoUnsaved(end, err)
		}
		return journalEnd(err)
	}
	if err := rn.recordTaskBefore(false); err != nil {
		return failed(err)
	}
	after, notice := t.after, ""
	if t.before != "" && (t.changing || after == "") {
		after, notice = rn.takeSnapshot(context.WithoutCancel(rn.ctx), "after this task")
	}
	failure := ""
	if after == "" {
		failure = t.failure
	}
	if err := rn.record(session.Entry{Type: session.RecordSnapshotAfter, Snapshot: after, Text: failure}); err != nil {
		return failed(err)
	}
	if t.before != "" || t.ran {
		edited := append(t.edited, rn.takeEdited()...)
		rn.mu.Lock()
		rn.undoable = append(rn.undoable, session.Undoable{ID: rn.taskID(), Prompt: t.prompt, At: t.at, Ended: time.Now(), Before: t.before, After: after, Failure: failure, Edited: edited, Repository: t.repository})
		rn.mu.Unlock()
	}
	for _, notice := range []string{notice, rn.refusedNotice(), rn.noteCheckFiles()} {
		if notice == "" {
			continue
		}
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice, Own: undoHints}); err != nil {
			return failed(fmt.Errorf("writing output: %w", err))
		}
	}
	return end
}

func (rn *run) noteCheckFiles() string {
	t := rn.task
	if t.before == "" || t.checked == "" || len(rn.checkHooks) == 0 {
		return ""
	}
	changed, err := rn.deps.Snapshots.Changed(context.WithoutCancel(rn.ctx), t.before, t.checked)
	if err != nil {
		return fmt.Sprintf("couldn't tell which files the model changed before the turn_end hook ran (%v)", domain.HideKeysInError(err, rn.cfg.HiddenKeys()))
	}
	rn.checkFiles = domain.ChangedCheckFiles(rn.checkHooks, rn.cfg.RootSpellings, session.ChangedPaths(changed))
	return ""
}

func (rn *run) refusedNotice() string {
	left := rn.deps.Snapshots.LeftOut()
	r := rn.Runner
	r.mu.Lock()
	defer r.mu.Unlock()
	var fresh []string
	for _, path := range left {
		if !r.toldLeftOut[path] {
			fresh = append(fresh, strconv.Quote(domain.HideKeysInProse(path, r.cfg.HiddenKeys())))
		}
	}
	if len(fresh) == 0 {
		return ""
	}
	if r.toldLeftOut == nil {
		r.toldLeftOut = map[string]bool{}
	}
	for _, path := range left {
		r.toldLeftOut[path] = true
	}
	return fmt.Sprintf(refusedNotice, strings.Join(fresh, ", "))
}

func (r *Runner) nameBackground(taskID, callID, shellID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.waiting[taskID][callID]; ok {
		r.waiting[taskID][callID] = shellID
	}
}

func (r *Runner) forgetBackground(taskID, callID string) {
	delete(r.waiting[taskID], callID)
	if len(r.waiting[taskID]) == 0 {
		delete(r.waiting, taskID)
	}
}

func (rn *run) backgroundEnded(callID string) func() {
	r, taskID := rn.Runner, rn.id
	r.mu.Lock()
	if r.waiting == nil {
		r.waiting = map[string]map[string]string{}
	}
	if r.waiting[taskID] == nil {
		r.waiting[taskID] = map[string]string{}
	}
	r.waiting[taskID][callID] = ""
	r.mu.Unlock()
	return func() {
		after, err := r.deps.Snapshots.Take(context.WithoutCancel(rn.ctx))
		if err != nil {
			after = ""
		}
		recordErr := r.deps.Journal.AppendSync(session.Entry{Type: session.RecordBackgroundEnded, RunID: taskID, CallID: callID, Snapshot: after})
		r := r.lockNewest()
		defer r.mu.Unlock()
		r.forgetBackground(taskID, callID)
		for i := range r.undoable {
			if r.undoable[i].ID == taskID {
				r.undoable[i].After, r.undoable[i].Ended = after, time.Now()
			}
		}
		switch {
		case err != nil:
			r.backgroundErr = fmt.Errorf("taking the snapshot after the background command of call %s ended: %w", callID, err)
		case recordErr != nil:
			r.backgroundErr = fmt.Errorf("recording the end of the background command of call %s: %w", callID, r.unsaved(recordErr))
		}
	}
}
