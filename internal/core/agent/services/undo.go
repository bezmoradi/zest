package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

var (
	_ sessionports.Undoer = (*Runner)(nil)

	ErrUndoBusy     = errors.New("/undo can't run while Zest is working; wait for the run to end, or press Esc to stop it")
	ErrUndoOff      = errors.New("this session takes no snapshots, so there is nothing to undo")
	ErrUndoOutdated = errors.New("the actions changed since /undo showed its plan; run /undo again")
)

const undoActive = "undo"

func (r *Runner) PlanUndo(ctx context.Context) (session.UndoPlan, error) {
	target, running, err := r.undoTarget()
	if err != nil {
		return session.UndoPlan{}, err
	}
	plan, err := r.deps.Snapshots.Plan(ctx, target)
	if err != nil || running == nil {
		return plan, err
	}
	if err := r.besideRunning(ctx, plan, *running); err != nil {
		return session.UndoPlan{}, err
	}
	plan.Running = running.Action
	plan.BesideRunning = true
	return plan, nil
}

func (r *Runner) besideRunning(ctx context.Context, plan session.UndoPlan, running session.Undoable) error {
	still := &session.CantUndoError{Target: running, Reason: stillRunning}
	if running.Before == "" {
		return still
	}
	now, err := r.deps.Snapshots.Take(ctx)
	if err != nil {
		return err
	}
	changed, err := r.deps.Snapshots.Changed(ctx, running.Before, now)
	if err != nil {
		return err
	}
	for _, name := range slices.Concat(plan.Restore, plan.Remove, plan.BringBack, plan.Conflicts) {
		if slices.Contains(changed, name) {
			still.Reason = stillRunning + ", and it changed " + name + ", which the action before it changed too"
			return still
		}
	}
	return nil
}

const stillRunning = "it is still running in the background; stop it in /shells, or wait for it to end, then run /undo again"

func (r *Runner) undoTarget() (session.Undoable, *session.Undoable, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.activeRun != "":
		return session.Undoable{}, nil, ErrUndoBusy
	case r.deps.Snapshots == nil:
		return session.Undoable{}, nil, ErrUndoOff
	}
	if err := r.backgroundErr; err != nil {
		r.backgroundErr = nil
		return session.Undoable{}, nil, err
	}
	i, running := r.undoOffered()
	if i < 0 && running < 0 {
		return session.Undoable{}, nil, session.ErrNothingToUndo
	}
	if i < 0 {
		return session.Undoable{}, nil, &session.CantUndoError{Target: r.undoable[running], Reason: stillRunning}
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
	if last < 0 || !r.running[r.undoable[last].ID] {
		return last, -1
	}
	for i := last - 1; i >= 0; i-- {
		if r.undoable[i].Changed() {
			return i, last
		}
	}
	return -1, last
}

func (r *Runner) Undo(ctx context.Context, plan session.UndoPlan, overwrite bool) (session.UndoRecord, error) {
	if err := r.claimUndo(plan.Target.ID); err != nil {
		return session.UndoRecord{}, err
	}
	defer r.setActiveRun("")
	rec, err := r.deps.Snapshots.Undo(ctx, plan, overwrite)
	if err != nil {
		return rec, err
	}
	notice := session.UndoNotice(plan.Target.Action, rec)
	if err := r.deps.Journal.AppendSync(session.Entry{Type: session.RecordUndo, Text: notice, Undo: rec}); err != nil {
		return rec, fmt.Errorf("the files went back, but recording the undo in the journal failed: %w", err)
	}
	r.mu.Lock()
	if i := slices.IndexFunc(r.undoable, func(u session.Undoable) bool { return u.ID == plan.Target.ID }); len(rec.Failed) == 0 && i >= 0 {
		r.undoable = slices.Delete(r.undoable, i, i+1)
	}
	r.pendingUndo = session.JoinNotices(r.pendingUndo, notice)
	r.mu.Unlock()
	return rec, nil
}

func (r *Runner) claimUndo(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRun != "" {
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
		if u.Changed() {
			return i
		}
	}
	return -1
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

func (r *Runner) takeUndoNotice() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := r.pendingUndo
	r.pendingUndo = ""
	return text
}

func (r *Runner) addUndoable(u session.Undoable) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.undoable = append(r.undoable, u)
}

func (rn *run) snapshots(a permission.Action) bool {
	return rn.deps.Snapshots != nil && rn.cfg.ParentCallID == "" && snapshotted(a)
}

func snapshotted(a permission.Action) bool {
	return a.Kind == permission.ActionCommand || a.Kind == permission.ActionEdit
}

func (rn *run) snapshot(what string) (string, error) {
	id, notice := rn.takeSnapshot(what)
	if notice == "" {
		return id, nil
	}
	return "", rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice})
}

func (rn *run) takeSnapshot(what string) (string, string) {
	started := time.Now()
	id, err := rn.deps.Snapshots.Take(rn.ctx)
	rn.trace("snapshot", "of", what, "ok", err == nil, "duration_ms", since(started))
	if err == nil || rn.ctx.Err() != nil || !rn.noteSnapshotFailure(err) {
		return id, ""
	}
	return "", fmt.Sprintf("couldn't take a snapshot of the project for %s (%v); /undo can't take back what it changes, except an edit of a file of up to 1 MiB, which the session journal keeps", what, err)
}

func (rn *run) snapshotBefore(callID string, a permission.Action, reuse string) (string, string) {
	if reuse != "" && !a.Background {
		return reuse, ""
	}
	return rn.takeSnapshot("call " + callID)
}

func (rn *run) hasHooks(event domain.HookEvent) bool {
	return slices.ContainsFunc(rn.cfg.Hooks, func(h domain.Hook) bool { return h.Event == event })
}

func (rn *run) keepPrevious(callID string, a permission.Action) (*session.FileCopy, error) {
	if a.Kind != permission.ActionEdit || a.Edit.Location != permission.LocationInside {
		return nil, nil
	}
	kept, err := rn.deps.Snapshots.Keep(a.Edit.Path)
	if err != nil {
		return nil, rn.emit(domain.Event{Kind: domain.EventNotice, Text: fmt.Sprintf("couldn't keep the previous content of %s for call %s (%v), so /undo can't take it back", a.Edit.Path, callID, err)})
	}
	return kept, nil
}

type afterCall struct {
	snapshot string
	left     string
	before   string
}

func (rn *run) snapshotBlocked(callID, before string, hook domain.Hook) *halt {
	after, err := rn.snapshot("the before_tool hook " + strings.Join(hook.Command, " "))
	if err != nil {
		return &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	if before == "" || after == "" {
		return nil
	}
	if rn.after == nil {
		rn.after = map[string]afterCall{}
	}
	rn.after[callID] = afterCall{snapshot: after, before: before}
	rn.addUndoable(session.Undoable{ID: callID, Action: session.Action{Kind: session.ActionHook, Tool: string(hook.Event), Command: strings.Join(hook.Command, " ")}, At: time.Now(), Before: before, After: after})
	return nil
}

func (rn *run) snapshotAfter(callID string, a permission.Action, started time.Time, before string, previous *session.FileCopy) *halt {
	if a.Background {
		rn.backgroundRan = true
		rn.addUndoable(session.Undoable{ID: callID, Action: actionRecord(a), At: started, Before: before})
		return nil
	}
	var after afterCall
	var err error
	if previous != nil {
		after.left, err = rn.deps.Snapshots.Sum(previous.Path)
		if err != nil {
			err = rn.emit(domain.Event{Kind: domain.EventNotice, Text: fmt.Sprintf("couldn't read %s after call %s (%v), so /undo can't take it back", previous.Path, callID, err)})
		}
	} else {
		after.snapshot, err = rn.snapshot("call " + callID)
	}
	if err != nil {
		return &halt{end: outputError(err), rest: domain.NotRunInterrupted}
	}
	if rn.after == nil {
		rn.after = map[string]afterCall{}
	}
	rn.after[callID] = after
	if !rn.backgroundRan {
		rn.lastAfter = after.snapshot
	}
	rn.addUndoable(session.Undoable{ID: callID, Action: actionRecord(a), At: started, Before: before, After: after.snapshot, Previous: previous, Left: after.left})
	return nil
}

func (rn *run) hookSnapshots(event domain.HookEvent) bool {
	return event == domain.HookTurnEnd && rn.deps.Snapshots != nil && rn.cfg.ParentCallID == ""
}

type hookSnapshot struct {
	id      string
	at      time.Time
	command string
	before  string
	after   string
}

func hookCommands(group []domain.Hook) string {
	commands := make([]string, 0, len(group))
	for _, h := range group {
		commands = append(commands, strings.Join(h.Command, " "))
	}
	return strings.Join(commands, session.HookCommandSeparator)
}

func (rn *run) snapshotHooks(group []domain.Hook) (hookSnapshot, error) {
	rn.hookRuns++
	snap := hookSnapshot{id: fmt.Sprintf("%s-hook-%d", rn.id, rn.hookRuns), at: time.Now(), command: hookCommands(group)}
	if rn.lastHookAfter != "" {
		snap.before, rn.lastHookAfter = rn.lastHookAfter, ""
		return snap, nil
	}
	var err error
	snap.before, err = rn.snapshot("the turn_end hook " + snap.command)
	return snap, err
}

func (rn *run) snapshotHooksAfter(snap hookSnapshot) (string, error) {
	after, err := rn.snapshot("the turn_end hook " + snap.command)
	if err != nil {
		return "", err
	}
	rn.addUndoable(session.Undoable{
		ID:     snap.id,
		Action: session.Action{Kind: session.ActionHook, Command: snap.command},
		At:     snap.at,
		Before: snap.before,
		After:  after,
	})
	if !rn.backgroundRan {
		rn.lastHookAfter = after
	}
	return after, nil
}

func (rn *run) backgroundEnded(callID string) func() {
	r := rn.Runner
	r.mu.Lock()
	if r.running == nil {
		r.running = map[string]bool{}
	}
	r.running[callID] = true
	r.mu.Unlock()
	return func() {
		after, err := r.deps.Snapshots.Take(context.WithoutCancel(rn.ctx))
		if err == nil {
			err = r.deps.Journal.AppendSync(session.Entry{Type: session.RecordBackgroundEnded, CallID: callID, Snapshot: after})
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.running, callID)
		if err != nil {
			r.backgroundErr = fmt.Errorf("taking the snapshot after the background command of call %s ended: %w", callID, err)
			return
		}
		for i := range r.undoable {
			if r.undoable[i].ID == callID {
				r.undoable[i].After = after
			}
		}
	}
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
