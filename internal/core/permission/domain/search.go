package domain

func (q SearchQuery) Describe(folder string) string {
	var text string
	switch {
	case q.Pattern != "" && q.Name != "":
		text = `"` + q.Pattern + `"` + " in files named " + q.Name
	case q.Pattern != "":
		text = `"` + q.Pattern + `"`
	default:
		text = "files named " + q.Name
	}
	if folder != "" && folder != "." {
		text += " under " + folder
	}
	return text
}

func (a Action) ReadsFiles() bool {
	return a.Kind == ActionRead || a.Kind == ActionSearch
}
