package domain

import (
	"fmt"
	"strings"
)

const (
	diffKiB       = 256
	diffOfFileKiB = 64
	DiffedFileMiB = 10
)

type NoLines int

const (
	LinesShown NoLines = iota
	NoLinesChanged
	NotText
	NotRead
	LooksSecret
	PastTheLimit
)

type FileState struct {
	Mode uint32
	Link bool
}

func (n NoLines) String() string {
	switch n {
	case NotText:
		return fmt.Sprintf("a binary file, or one over %d MiB: its lines aren't shown", DiffedFileMiB)
	case NotRead:
		return "Zest couldn't read it, so its lines aren't known"
	case LooksSecret:
		return "its name looks secret: its lines aren't shown"
	case PastTheLimit:
		return fmt.Sprintf("too long, and the rest isn't shown: `/diff` shows up to %d KiB of a file's changes and %d KiB in all", diffOfFileKiB, diffKiB)
	case LinesShown, NoLinesChanged:
	}
	return ""
}

func (s FileState) Executable() bool {
	return s.Mode&0o111 != 0
}

type FileDiff struct {
	Path    string
	Change  FileChange
	Before  FileState
	After   FileState
	Lines   string
	NoLines NoLines
}

func (d FileDiff) ModeChanged() bool {
	return d.Change == FileChanged && d.Before.Link == d.After.Link && d.Before.Mode != d.After.Mode
}

func (d FileDiff) WithoutLines(why NoLines) FileDiff {
	d.Lines, d.NoLines = "", why
	return d
}

type DiffRoom struct {
	used int
}

func (r *DiffRoom) Keep(lines string) (kept string, whole bool) {
	most := min(diffKiB<<10-r.used, diffOfFileKiB<<10)
	whole = len(lines) <= most
	if !whole {
		lines = lines[:strings.LastIndexByte(lines[:most], '\n')+1]
	}
	r.used += len(lines)
	return lines, whole
}

type TaskDiff struct {
	Task         Undoable
	Files        []FileDiff
	NotCovered   []string
	StillRunning bool
}

type NothingToShowError struct {
	Ran    bool
	Undone bool
}

func (e *NothingToShowError) OwnWords() []string { return []string{e.Error()} }

func (e *NothingToShowError) Error() string {
	switch {
	case e.Undone:
		return "every task in this session that changed files `/diff` covers is undone, so there is nothing to show"
	case e.Ran:
		return "the tasks of this session changed nothing `/diff` covers. It covers files in the project folder, except those git ignores and those in a nested git repository, such as a submodule."
	}
	return "no task in this session changed files, so there is nothing to show"
}
