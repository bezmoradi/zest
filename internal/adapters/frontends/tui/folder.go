package tui

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const shownFolders = 2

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
	if project, ok := gitProject(root); ok {
		name := filepath.Base(project)
		rel, err := filepath.Rel(project, root)
		if err != nil || rel == "." {
			return name
		}
		return name + "/" + lastFolders(strings.Split(filepath.ToSlash(rel), "/"))
	}
	short := shortPath(root, home)
	parts := strings.FieldsFunc(short, func(r rune) bool { return r == '/' })
	if len(parts) <= shownFolders+1 {
		return short
	}
	return ellipsis + "/" + strings.Join(parts[len(parts)-shownFolders:], "/")
}

func lastFolders(parts []string) string {
	if len(parts) <= shownFolders {
		return strings.Join(parts, "/")
	}
	return ellipsis + "/" + strings.Join(parts[len(parts)-shownFolders:], "/")
}

func gitProject(root string) (string, bool) {
	for dir := filepath.Clean(root); ; {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return dir, true
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
