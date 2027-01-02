package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

func ShownEditPath(path, root, home string) string {
	if root != "" && filepath.IsAbs(path) && within(path, root) {
		if rel, err := filepath.Rel(root, path); err == nil && rel != "." {
			return Tilde(filepath.ToSlash(rel), home)
		}
	}
	return Tilde(path, home)
}

func Tilde(path, home string) string {
	if strings.HasPrefix(path, "~") {
		return "./" + path
	}
	if home == "" || !filepath.IsAbs(path) || !within(path, home) {
		return path
	}
	rel, err := filepath.Rel(home, path)
	if err != nil {
		return path
	}
	if rel == "." {
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}

func homeSettings(path, home string) bool {
	if path == "" || home == "" || !within(path, home) {
		return false
	}
	rel, err := filepath.Rel(foldedPath(home), foldedPath(path))
	return err == nil && rel != "." && strings.HasPrefix(rel, ".")
}

func inRepositoryFolder(path string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(filepath.Clean(path)), "/"), func(part string) bool { return SameName(part, gitFolderName) })
}

func foldedPath(path string) string {
	return filepath.Clean(FoldName(filepath.Clean(path)))
}

func namedBelow(path, folder string) bool {
	below, inside := strings.CutPrefix(path, folder)
	below, separated := strings.CutPrefix(below, string(filepath.Separator))
	return folder != "" && inside && separated && filepath.IsLocal(below) && plainASCII(below)
}

func within(path, folder string) bool {
	return namedBelow(path, folder) || exactlyWithin(path, folder) || exactlyWithin(foldedPath(path), foldedPath(folder))
}

func exactlyWithin(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && filepath.IsLocal(rel)
}
