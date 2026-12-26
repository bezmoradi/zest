package domain

const (
	notChecked = "; files that /undo doesn't cover, such as those git ignores, aren't checked"

	buildUnchanged     = "this build changed no file in the project" + notChecked
	buildChanged       = "this build changed "
	buildEditedOutside = "this build also edited files outside the project: "
	maxNamedFiles      = 5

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
	Unchanged     bool
	ChangedCount  int
	ChangedFiles  []ChangedFile
	EditedOutside []string
}

func (c BuildChanges) Facts() []string {
	var facts []string
	if c.Unchanged {
		facts = append(facts, buildUnchanged)
	}
	if c.ChangedCount > 0 {
		var names []string
		for _, f := range c.ChangedFiles {
			names = append(names, f.label())
		}
		facts = append(facts, buildChanged+CountOf(c.ChangedCount, "file", "files")+": "+firstOf(names, maxNamedFiles, c.ChangedCount)+notChecked)
	}
	if len(c.EditedOutside) > 0 {
		facts = append(facts, buildEditedOutside+FirstNamed(c.EditedOutside, maxNamedFiles))
	}
	return facts
}
