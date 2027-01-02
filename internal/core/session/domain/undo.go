package domain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const RepositoryUnknown = "unknown"

type Undoable struct {
	ID         string
	Prompt     string
	At         time.Time
	Ended      time.Time
	Before     string
	After      string
	Waiting    int
	Failure    string
	Edited     []string
	Repository string
	Tried      bool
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

const folderEnd = "/"

func IsFolder(path string) bool {
	return strings.HasSuffix(path, folderEnd)
}

func AnyFolder(paths ...string) bool {
	return slices.ContainsFunc(paths, IsFolder)
}

type UndoPaths struct {
	Restore   []string
	Remove    []string
	BringBack []string
	Conflicts []string
}

func (p UndoPaths) Empty() bool {
	return len(p.Restore)+len(p.Remove)+len(p.BringBack)+len(p.Conflicts) == 0
}

func (p UndoPaths) where(keep func(name string) bool) UndoPaths {
	only := func(names []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !keep(name) })
	}
	return UndoPaths{Restore: only(p.Restore), Remove: only(p.Remove), BringBack: only(p.BringBack), Conflicts: only(p.Conflicts)}
}

type UncoveredReason int

const (
	InRepository UncoveredReason = iota + 1
	WasRepository
	OlderThanTask
	ClosedByTask
	ClosedBefore
	SameFile
)

type Uncovered struct {
	Path   string
	Reason UncoveredReason
}

type UndoPlan struct {
	UndoPaths

	Target          Undoable
	Edited          map[string]bool
	OnlyModes       map[string]bool
	NotCovered      []string
	Uncovered       []Uncovered
	Closed          []string
	RepositoryMoved bool
	RepositoryErr   error
	RepositoryTook  time.Duration
	CommitsUnknown  bool
	AsBefore        bool

	OtherSessions    []string
	OtherSessionsErr error

	PassedOver    []string
	Running       string
	BesideRunning bool
}

func (p UndoPlan) Empty() bool {
	return p.UndoPaths.Empty() && len(p.Uncovered) == 0
}

func (p UndoPlan) ReplacesFiles() bool {
	return slices.ContainsFunc(slices.Concat(p.Restore, p.Remove, p.Conflicts), func(name string) bool { return !IsFolder(name) && !p.OnlyModes[name] })
}

func (p UndoPlan) UncoveredPaths() []string {
	names := make([]string, 0, len(p.Uncovered))
	for _, u := range p.Uncovered {
		names = append(names, u.Path)
	}
	return names
}

func (p UndoPlan) UncoveredFor(reason UncoveredReason) []string {
	var names []string
	for _, u := range p.Uncovered {
		if u.Reason == reason {
			names = append(names, u.Path)
		}
	}
	return names
}

func (p UndoPlan) ByEdits() UndoPaths {
	return p.where(func(name string) bool { return p.Edited[name] })
}

func (p UndoPlan) WhileItRan() UndoPaths {
	return p.where(func(name string) bool { return !p.Edited[name] })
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
		slices.Equal(p.BringBack, q.BringBack) && slices.Equal(p.Conflicts, q.Conflicts) &&
		slices.Equal(p.Uncovered, q.Uncovered)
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

type UndoProgress func(done, total int)

type KeptFiles struct {
	Count  int
	Folder string
}

func (k KeptFiles) Line() string {
	if k.Count == 1 {
		return "kept the 1 file it replaced or removed in " + k.Folder
	}
	return fmt.Sprintf("kept the %d files it replaced or removed in %s", k.Count, k.Folder)
}

func KeptLines(kept []KeptFiles, earlier []string) []string {
	var lines []string
	for _, k := range kept {
		if k.Count > 0 {
			lines = append(lines, k.Line())
		}
	}
	for _, folder := range earlier {
		lines = append(lines, "a stopped undo may have kept files in "+folder+", which Zest can't use now")
	}
	return lines
}

type UndoRecord struct {
	ID          string
	Began       time.Time
	Restored    []string
	Removed     []string
	BroughtBack []string
	Left        []string
	Failed      []string
	Unchecked   []string
	NotCovered  []string
	NotCleared  []string
	Kept        KeptFiles
	KeptEarlier []string
}

func (r UndoRecord) NothingBack() bool {
	return len(r.Left)+len(r.NotCovered) > 0 && len(r.Changed())+len(r.Failed)+len(r.Unchecked) == 0
}

func (r UndoRecord) Finished() bool {
	return len(r.Failed)+len(r.Unchecked) == 0
}

func (r UndoRecord) Wrote() bool {
	return len(r.Changed())+len(r.Unchecked) > 0
}

func (r UndoRecord) Changed() []string {
	out := append([]string(nil), r.Restored...)
	out = append(out, r.BroughtBack...)
	return append(out, r.Removed...)
}

type UndoneSince struct {
	Changed     []string
	Left        []string
	Failed      []string
	Unchecked   []string
	NotCovered  []string
	NotCleared  []string
	Kept        []KeptFiles
	KeptEarlier []string
	Blocked     *CantUndoError
}

func (u *UndoneSince) Add(r UndoRecord) {
	u.Changed = withNew(u.Changed, r.Changed())
	u.Left = withNew(u.Left, r.Left)
	u.Failed = withNew(u.Failed, r.Failed)
	u.Unchecked = withNew(u.Unchecked, r.Unchecked)
	u.NotCovered = withNew(u.NotCovered, r.NotCovered)
	u.NotCleared = withNew(u.NotCleared, r.NotCleared)
	u.KeptEarlier = withNew(u.KeptEarlier, r.KeptEarlier)
	if r.Kept.Count > 0 {
		u.Kept = append(u.Kept, r.Kept)
	}
}

func (u *UndoneSince) AddNotCovered(names []string) {
	u.NotCovered = withNew(u.NotCovered, names)
}

func withNew(names, more []string) []string {
	known := make(map[string]bool, len(names)+len(more))
	for _, name := range names {
		known[name] = true
	}
	for _, name := range more {
		if !known[name] {
			known[name] = true
			names = append(names, name)
		}
	}
	return names
}

func (u UndoneSince) ForkNotice() string {
	if len(u.Changed)+len(u.Left)+len(u.Failed)+len(u.Unchecked)+len(u.NotCovered) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Zest note: this conversation was forked from another session at this point")
	if len(u.Changed) > 0 {
		b.WriteString(", and the user undid the file changes that session made after it")
	}
	b.WriteString(".")
	writeFileGroups(&b, u.Changed, u.Failed, u.Unchecked, u.Left, "")
	writeNotCovered(&b, u.NotCovered)
	b.WriteString(" Read a file again before you rely on its content.")
	return b.String()
}

const mostNamed = 200

func listed(names []string) string {
	return strings.Join(Shorten(names), ", ")
}

func Shorten(names []string) []string {
	if len(names) <= mostNamed {
		return names
	}
	depth := 0
	for _, name := range names {
		depth = max(depth, strings.Count(name, folderEnd))
	}
	for ; ; depth-- {
		counts, first := map[string]int{}, map[string]string{}
		var order []string
		for _, name := range names {
			folder := folderAt(name, depth)
			if counts[folder]++; counts[folder] == 1 {
				first[folder] = name
				order = append(order, folder)
			}
		}
		if len(order) > mostNamed && depth > 0 {
			continue
		}
		short := make([]string, 0, len(order))
		for _, folder := range order {
			if counts[folder] == 1 {
				short = append(short, first[folder])
				continue
			}
			short = append(short, fmt.Sprintf("%s* (%d paths)", folder, counts[folder]))
		}
		return short
	}
}

func folderAt(name string, depth int) string {
	end := 0
	for range depth {
		next := strings.Index(name[end:], folderEnd)
		if next < 0 {
			break
		}
		end += next + 1
	}
	return name[:end]
}

func writeFileGroups(b *strings.Builder, changed, failed, unchecked, left []string, before string) {
	if len(changed) > 0 {
		fmt.Fprintf(b, " These files went back to how they were%s: %s.", before, listed(changed))
	}
	if len(failed) > 0 {
		fmt.Fprintf(b, " These files are still not as they were%s: %s.", before, listed(failed))
	}
	if len(unchecked) > 0 {
		fmt.Fprintf(b, " Zest couldn't check whether these files went back: %s.", listed(unchecked))
	}
	if len(left) > 0 {
		fmt.Fprintf(b, " These files had changed since and were left as they are: %s.", listed(left))
	}
	if AnyFolder(slices.Concat(changed, failed, unchecked, left)...) {
		b.WriteString(" A path that ends in / is a folder, and only its permissions are meant.")
	}
}

func writeNotCovered(b *strings.Builder, names []string) {
	if len(names) > 0 {
		fmt.Fprintf(b, " Undo doesn't cover these files and left them as they are: %s.", listed(names))
	}
}

func UndoNotice(u Undoable, r UndoRecord) string {
	var b strings.Builder
	switch {
	case r.NothingBack():
		fmt.Fprintf(&b, "Zest note: the user tried to undo your earlier task %s, but none of its file changes went back.", u.Named())
	case r.Finished():
		fmt.Fprintf(&b, "Zest note: the user undid your earlier task %s.", u.Named())
	default:
		fmt.Fprintf(&b, "Zest note: the user tried to undo your earlier task %s, but the undo didn't finish.", u.Named())
	}
	writeFileGroups(&b, r.Changed(), r.Failed, r.Unchecked, r.Left, " before it")
	writeNotCovered(&b, r.NotCovered)
	b.WriteString(" Read a file again before you rely on its content.")
	return b.String()
}

func firstLine(s string) string {
	line, _, cut := strings.Cut(s, "\n")
	if cut {
		return line + "…"
	}
	return line
}

type LeftAloneError struct {
	Uncovered bool
}

func (e *LeftAloneError) Error() string {
	if e.Uncovered {
		return "nothing was undone: every file under Leave alone has changed again since the task; `/undo overwrite` puts those back all the same, and what is under Not covered stays as it is"
	}
	return "nothing was undone: every file the task changed has changed again since; `/undo overwrite` puts them back all the same"
}

func (e *LeftAloneError) OwnWords() []string { return []string{e.Error()} }

var ErrUndoStopped = conversation.OwnErrorf("you stopped it; what is back stays back, and the next `/undo` takes back the rest")

func UndoErrorf(format string, args ...any) error {
	return conversation.OwnErrorf(format, args...)
}

type TookTooLongError struct {
	Limit time.Duration
}

func (e *TookTooLongError) Error() string { return "it " + e.Took() }

func (e *TookTooLongError) Took() string {
	return "took longer than " + e.Limit.Truncate(time.Second).String()
}

type UndoNotSavedError struct {
	Finished bool
	Err      error
}

func (e *UndoNotSavedError) Error() string {
	return "files went back, but the undo wasn't saved, so the model won't know of it: " + e.Err.Error()
}

func (e *UndoNotSavedError) Unwrap() error { return e.Err }

func UndoState(err error) string {
	if unsaved, ok := errors.AsType[*UndoNotSavedError](err); ok && unsaved.Finished {
		return ""
	}
	return " didn't finish"
}

type NothingToUndoError struct {
	Undone     bool
	PassedOver bool
	Ran        bool
	AsBefore   bool
	ReviewRan  bool
	NotCovered []string
}

const (
	alsoNotOfReview = " Nor does it cover what the commands of a `/review` changed."
	notOfReview     = "; `/undo` doesn't cover what the commands of a `/review` changed"
)

func (e *NothingToUndoError) OwnWords() []string {
	bare := *e
	bare.NotCovered = nil
	return []string{bare.tasks(), alsoNotOfReview, notOfReview}
}

func (e *NothingToUndoError) Error() string {
	switch {
	case e.ReviewRan && e.Ran:
		return e.tasks() + alsoNotOfReview
	case e.ReviewRan:
		return e.tasks() + notOfReview
	}
	return e.tasks()
}

func (e *NothingToUndoError) tasks() string {
	switch {
	case !e.Ran && e.PassedOver:
		return "nothing is left to undo: every task in this session that changed files is undone, or `/undo` passed over it since none of its changes could go back"
	case !e.Ran && e.Undone:
		return "every task in this session that changed files is undone, so there is nothing left to undo"
	case !e.Ran:
		return "no task in this session changed files, so there is nothing to undo"
	}
	if e.AsBefore {
		return e.asBefore()
	}
	text := "there is nothing `/undo` can take back: "
	if e.Undone {
		text = "nothing is left that `/undo` can take back: "
	}
	text += "it covers only files in the project folder that git doesn't ignore, not ignored files, files in a nested git repository such as a submodule, or files outside the project."
	return text + e.stay()
}

func (e *NothingToUndoError) asBefore() string {
	return "there is nothing to undo now: the files that tasks of this session changed are as they were before. If their changes come back, such as with `git stash pop` or `git switch`, run `/undo` again." + e.stay()
}

func (e *NothingToUndoError) stay() string {
	if len(e.NotCovered) == 0 {
		return ""
	}
	return " The tasks' edits of " + strings.Join(e.NotCovered, ", ") + " stay."
}

type TooBigError struct {
	Limit int64
}

func (e *TooBigError) Error() string {
	return fmt.Sprintf("the project's files that git doesn't ignore are over %d MiB, so Zest takes no snapshots in this session", e.Limit>>20)
}

type CantUndoError struct {
	Target Undoable
	Reason string
	Own    []string
}

func (e *CantUndoError) OwnWords() []string { return e.Own }

func (e *CantUndoError) Error() string {
	return fmt.Sprintf("the last task that changed files, %s, can't be undone: %s", e.Target.Named(), e.Reason)
}

func RanTaskDuring(entries []Entry, from, to time.Time) bool {
	open := map[string]int{}
	background := map[string]bool{}
	for _, e := range entries {
		switch e.Type {
		case RecordSnapshotBefore:
			if !e.Time.After(to) {
				open[e.RunID] = 1
			}
		case RecordToolRequested:
			background[e.CallID] = e.Action.runsInBackground()
		case RecordToolLaunched:
			if open[e.RunID] > 0 && background[e.CallID] {
				open[e.RunID]++
			}
		case RecordSnapshotAfter, RecordBackgroundEnded:
			if open[e.RunID] > 0 && !e.Time.Before(from) {
				return true
			}
			if open[e.RunID]--; open[e.RunID] <= 0 {
				delete(open, e.RunID)
			}
		case RecordUndo:
			if e.Undo.Wrote() && !e.Time.Before(from) && !e.Undo.Began.After(to) {
				return true
			}
		}
	}
	return len(open) > 0
}

func SnapshotsBeforeCalls(entries []Entry) map[string]string {
	before := map[string]string{}
	out := map[string]string{}
	for _, e := range entries {
		switch {
		case e.Type == RecordForked:
			clear(before)
		case e.Type == RecordSnapshotBefore:
			before[e.RunID] = e.Snapshot
		case e.Type == RecordToolStarted && e.ParentCallID == "":
			if b, ok := before[e.RunID]; ok && b != "" {
				out[e.CallID] = b
			}
		}
	}
	return out
}
