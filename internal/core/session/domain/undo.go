package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type Undoable struct {
	ID       string
	Action   Action
	At       time.Time
	Before   string
	After    string
	Previous *FileCopy
	Left     string
}

type FileCopy struct {
	Path    string
	Absent  bool
	Content []byte
}

const MaxFileCopy = 1 << 20

func (u Undoable) Missing() string {
	switch {
	case u.Action.Background && u.Before != "" && u.After == "":
		return "Zest stopped before the command it ran in the background ended, so it has no snapshot of what the command left"
	case u.Previous != nil && u.Left != "":
		return ""
	case u.Before == "" || u.After == "":
		return "Zest couldn't take a snapshot of the project around it"
	}
	return ""
}

func (u Undoable) Changed() bool {
	return u.Before == "" || u.Before != u.After
}

type UndoPlan struct {
	Target    Undoable
	Restore   []string
	Remove    []string
	BringBack []string
	Conflicts []string

	Running       Action
	BesideRunning bool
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
}

func (r UndoRecord) Changed() []string {
	out := append([]string(nil), r.Restored...)
	out = append(out, r.BroughtBack...)
	return append(out, r.Removed...)
}

func UndoNotice(a Action, r UndoRecord) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Zest note: the user undid your earlier action (%s), so its file changes are gone.", describeAction(a))
	if paths := r.Changed(); len(paths) > 0 {
		fmt.Fprintf(&b, " These files went back to how they were before it: %s.", strings.Join(paths, ", "))
	}
	if len(r.Left) > 0 {
		fmt.Fprintf(&b, " These files had changed since and were left as they are: %s.", strings.Join(r.Left, ", "))
	}
	b.WriteString(" Read a file again before you rely on its content.")
	return b.String()
}

func describeAction(a Action) string {
	switch a.Kind {
	case ActionEdit:
		return "an edit of " + a.Path
	case ActionCommand:
		return a.Tool + " command " + firstLine(a.Command)
	case ActionHook:
		if a.Tool == "before_tool" {
			return "the before_tool hook " + firstLine(a.Command)
		}
		return "the turn_end hook " + firstLine(a.Command)
	}
	return a.Tool
}

func firstLine(s string) string {
	line, _, cut := strings.Cut(s, "\n")
	if cut {
		return line + " …"
	}
	return line
}

func ActionLine(a Action) string {
	return describeAction(a)
}

const HookCommandSeparator = ", "

func Snapshotted(a Action) bool {
	return a.Kind == ActionCommand || a.Kind == ActionEdit
}

var ErrNothingToUndo = errors.New("no action in this session changed files, so there is nothing to undo")

type CantUndoError struct {
	Target Undoable
	Reason string
}

func (e *CantUndoError) Error() string {
	return fmt.Sprintf("the last action that changed files, %s, can't be undone: %s", describeAction(e.Target.Action), e.Reason)
}

func BeforeSnapshots(entries []Entry) map[string]string {
	out := map[string]string{}
	for _, e := range entries {
		if e.Type == RecordToolStarted && e.ParentCallID == "" && e.Snapshot != "" {
			out[e.CallID] = e.Snapshot
		}
	}
	return out
}
