package tui

import "strings"

const shownFolders = 3

type folderLabel struct {
	root  string
	label string
}

func (m *model) folderLabel(root string) string {
	if m.folder.root != root {
		m.folder = folderLabel{root: root, label: labelFor(root, m.home)}
	}
	return m.folder.label
}

func labelFor(root, home string) string {
	short := shortPath(root, home)
	parts := strings.FieldsFunc(short, func(r rune) bool { return r == '/' })
	if len(parts) <= shownFolders+1 {
		return short
	}
	return ellipsis + "/" + strings.Join(parts[len(parts)-shownFolders:], "/")
}
