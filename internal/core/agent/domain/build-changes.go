package domain

import permission "github.com/bezmoradi/zest/internal/core/permission/domain"

const (
	notChecked = "; files that /undo doesn't cover, such as those git ignores, aren't checked"

	buildUnchanged     = "this build changed no file in the project" + notChecked
	buildChanged       = "this build changed "
	buildEditedOutside = "this build also edited files outside the project: "
	buildCheckFiles    = "; tests and build files among them: "
	builderMade        = "the builder made "
	afterItsReport     = " after its report that could change something, so the report's evidence may be out of date"
	maxNamedFiles      = 5
	maxNamedChecks     = 100
	maxRecordedFiles   = 100

	fileChanged = "changed"
)

type ChangedFile struct {
	Path string
	How  string
}

func (f ChangedFile) label() string {
	if f.How == fileChanged {
		return f.Path
	}
	return f.Path + " (" + f.How + ")"
}

type BuildChanges struct {
	Unchanged        bool
	ChangedCount     int
	ChangedFiles     []ChangedFile
	EditedOutside    []string
	CallsAfterReport int
}

func (c BuildChanges) Facts() []string {
	var facts []string
	if c.CallsAfterReport > 0 {
		facts = append(facts, builderMade+CountOf(c.CallsAfterReport, "call", "calls")+afterItsReport)
	}
	if c.Unchanged {
		facts = append(facts, buildUnchanged)
	}
	if c.ChangedCount > 0 {
		var names []string
		for _, f := range c.ChangedFiles {
			names = append(names, f.label())
		}
		named := buildChanged + CountOf(c.ChangedCount, "file", "files") + ": " + firstOf(names, maxNamedFiles, c.ChangedCount)
		if checks := c.unnamedCheckFiles(); len(checks) > 0 {
			named += buildCheckFiles + FirstNamed(checks, maxNamedChecks)
		}
		facts = append(facts, named+notChecked)
	}
	if len(c.EditedOutside) > 0 {
		facts = append(facts, buildEditedOutside+FirstNamed(c.EditedOutside, maxNamedFiles))
	}
	return facts
}

func (c BuildChanges) unnamedCheckFiles() []string {
	var names []string
	for _, f := range c.ChangedFiles[min(len(c.ChangedFiles), maxNamedFiles):] {
		if isCheckFile(f.Path) {
			names = append(names, f.label())
		}
	}
	return names
}

func RecordsChangedFile(place int, path string) bool {
	return place < maxRecordedFiles || isCheckFile(path)
}

func CouldChangeSomething(a permission.Action, o Outcome) bool {
	switch {
	case ReadOnlyAction(a) || a.Kind == permission.ActionNotes || a.Kind == permission.ActionBuildReport:
		return false
	case a.Kind == permission.ActionEdit:
		return o.Status == StatusCompleted
	}
	return o.Status != StatusNotRun && !o.NeverStarted
}
