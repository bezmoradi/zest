package domain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

type Undoable struct {
	ID      string
	Prompt  string
	At      time.Time
	Before  string
	After   string
	Waiting int
	Failure string
}

func (u Undoable) Missing() string {
	switch {
	case u.Waiting > 0:
		return "Zest stopped before a command it ran in the background ended, so it has no snapshot of what the command left"
	case (u.Before == "" || u.After == "") && u.Failure != "":
		return "Zest couldn't take a snapshot of the project around it (" + u.Failure + ")"
	case u.Before == "" || u.After == "":
		return "Zest couldn't take a snapshot of the project around it"
	}
	return ""
}

func (u Undoable) Changed() bool {
	return u.Before == "" || u.Before != u.After
}

func (u Undoable) Line() string {
	if line := firstLine(strings.TrimSpace(u.Prompt)); line != "" {
		return line
	}
	return "the request sent again"
}

func (u Undoable) Named() string {
	return `"` + u.Line() + `"`
}

type UndoPlan struct {
	Target    Undoable
	Restore   []string
	Remove    []string
	BringBack []string
	Conflicts []string

	Running       string
	BesideRunning bool
}

type PathChange struct {
	WasAbsent bool
	NowAbsent bool
}

func PlanUndo(target Undoable, changed map[string]PathChange, changedSince map[string]bool) UndoPlan {
	p := UndoPlan{Target: target}
	for _, name := range slices.Sorted(maps.Keys(changed)) {
		c := changed[name]
		switch {
		case changedSince[name]:
			p.Conflicts = append(p.Conflicts, name)
		case c.WasAbsent:
			p.Remove = append(p.Remove, name)
		case c.NowAbsent:
			p.BringBack = append(p.BringBack, name)
		default:
			p.Restore = append(p.Restore, name)
		}
	}
	return p
}

func (p UndoPlan) Same(q UndoPlan) bool {
	return slices.Equal(p.Restore, q.Restore) && slices.Equal(p.Remove, q.Remove) &&
		slices.Equal(p.BringBack, q.BringBack) && slices.Equal(p.Conflicts, q.Conflicts)
}

func (p UndoPlan) Steps(overwrite bool, changed map[string]PathChange) (restore, remove, left []string) {
	restore = slices.Concat(p.Restore, p.BringBack)
	remove = slices.Clone(p.Remove)
	if !overwrite {
		return restore, remove, p.Conflicts
	}
	for _, name := range p.Conflicts {
		if changed[name].WasAbsent {
			remove = append(remove, name)
		} else {
			restore = append(restore, name)
		}
	}
	return restore, remove, nil
}

func (p UndoPlan) Empty() bool {
	return len(p.Restore)+len(p.Remove)+len(p.BringBack)+len(p.Conflicts) == 0
}

type UndoRecord struct {
	ID          string
	Restored    []string
	Removed     []string
	BroughtBack []string
	Left        []string
	Failed      []string
	Unchecked   []string
}

func (r UndoRecord) Finished() bool {
	return len(r.Failed)+len(r.Unchecked) == 0
}

func (r UndoRecord) Changed() []string {
	out := append([]string(nil), r.Restored...)
	out = append(out, r.BroughtBack...)
	return append(out, r.Removed...)
}

type UndoneSince struct {
	Changed   []string
	Left      []string
	Failed    []string
	Unchecked []string
	Blocked   *CantUndoError
	Notice    string
}

func (u *UndoneSince) Add(target Undoable, r UndoRecord) {
	u.Changed = append(u.Changed, r.Changed()...)
	u.Left = append(u.Left, r.Left...)
	u.Failed = append(u.Failed, r.Failed...)
	u.Unchecked = append(u.Unchecked, r.Unchecked...)
	u.Notice = JoinNotices(u.Notice, UndoNotice(target, r))
}

func UndoNotice(u Undoable, r UndoRecord) string {
	var b strings.Builder
	if r.Finished() {
		fmt.Fprintf(&b, "Zest note: the user undid your earlier task %s, so its file changes are gone.", u.Named())
	} else {
		fmt.Fprintf(&b, "Zest note: the user tried to undo your earlier task %s, but the undo didn't finish.", u.Named())
	}
	if paths := r.Changed(); len(paths) > 0 {
		fmt.Fprintf(&b, " These files went back to how they were before it: %s.", strings.Join(paths, ", "))
	}
	if len(r.Failed) > 0 {
		fmt.Fprintf(&b, " These files are still not as they were before it: %s.", strings.Join(r.Failed, ", "))
	}
	if len(r.Unchecked) > 0 {
		fmt.Fprintf(&b, " Zest couldn't check whether these files went back: %s.", strings.Join(r.Unchecked, ", "))
	}
	if len(r.Left) > 0 {
		fmt.Fprintf(&b, " These files had changed since and were left as they are: %s.", strings.Join(r.Left, ", "))
	}
	b.WriteString(" Read a file again before you rely on its content.")
	return b.String()
}

func firstLine(s string) string {
	line, _, cut := strings.Cut(s, "\n")
	if cut {
		return line + " …"
	}
	return line
}

var ErrNothingToUndo = errors.New("no task in this session changed files, so there is nothing to undo")

type CantUndoError struct {
	Target Undoable
	Reason string
}

func (e *CantUndoError) Error() string {
	return fmt.Sprintf("the last task that changed files, %s, can't be undone: %s", e.Target.Named(), e.Reason)
}

type CallTask struct {
	RunID  string
	Before string
}

func CallTasks(entries []Entry) map[string]CallTask {
	before := map[string]string{}
	out := map[string]CallTask{}
	for _, e := range entries {
		switch {
		case e.Type == RecordForked:
			clear(before)
		case e.Type == RecordSnapshotBefore:
			before[e.RunID] = e.Snapshot
		case e.Type == RecordToolStarted && e.ParentCallID == "":
			if b, ok := before[e.RunID]; ok && b != "" {
				out[e.CallID] = CallTask{RunID: e.RunID, Before: b}
			}
		}
	}
	return out
}
