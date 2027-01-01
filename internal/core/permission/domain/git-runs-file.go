package domain

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	headFile         = "HEAD"
	hooksFolder      = "hooks"
	infoFolder       = "info"
	submodulesFolder = "modules"
	worktreesFolder  = "worktrees"
)

var (
	gitSettingsFiles = []string{"config", "config.worktree", "commondir"}
	gitPlainFiles    = []string{"HEAD", "ORIG_HEAD", "FETCH_HEAD", "MERGE_HEAD", "COMMIT_EDITMSG", "MERGE_MSG", "description", "index", "packed-refs", "shallow"}
	gitInfoFiles     = []string{"attributes", "exclude", "sparse-checkout"}
)

func (p Places) GitRunsFile(path string) bool {
	if path == "" {
		return false
	}
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for i, part := range parts {
		if SameName(part, ".git") && runsInGitFolder(parts[i+1:]) {
			return true
		}
	}
	return p.IsRepository != nil && p.runsInRepository(parts)
}

func (p Places) runsInRepository(parts []string) bool {
	for i := range len(parts) {
		if runsInGitFolder(parts[i+1:]) && p.repositoryAt(parts[:i+1]) {
			return true
		}
	}
	return false
}

func (p Places) repositoryAt(parts []string) bool {
	return p.IsRepository(filepath.FromSlash(strings.Join(parts, "/") + "/"))
}

type repositoryWalk struct {
	places Places
	folder string
	found  string
}

func (w *repositoryWalk) meets(rel string, entry fs.DirEntry) (repository, below string, inside bool) {
	if below, inside = strings.CutPrefix(rel, w.found); w.found != "" && inside {
		return path.Clean(w.found), below, true
	}
	above, name := path.Split(rel)
	if entry.IsDir() || name != headFile || w.places.IsRepository == nil || !w.places.IsRepository(path.Join(filepath.ToSlash(w.folder), above)) {
		return "", "", false
	}
	w.found = above
	return path.Clean(above), name, true
}

func (s Spot) gitRunsWritten(path string) bool {
	if !s.Places.GitRunsFile(path) {
		return false
	}
	folder := filepath.Dir(path)
	isFile := s.Exists != nil && s.IsFolder != nil && s.Exists(folder) && !s.IsFolder(folder)
	return !isFile || s.Places.GitRunsFile(folder)
}

func runsInGitFolder(rest []string) bool {
	switch {
	case len(rest) == 0, SameName(rest[0], hooksFolder):
		return true
	case SameName(rest[0], submodulesFolder):
		return !keptInSubmodule(rest[1:])
	case SameName(rest[0], worktreesFolder):
		return len(rest) <= 2 || runsInGitFolder(rest[2:])
	}
	return len(rest) == 1 && namedAs(rest[0], gitSettingsFiles)
}

func keptInSubmodule(rest []string) bool {
	if len(rest) < 2 || slices.ContainsFunc(rest, func(part string) bool { return SameName(part, hooksFolder) }) {
		return false
	}
	folder, name := rest[len(rest)-2], rest[len(rest)-1]
	return namedAs(name, gitPlainFiles) || SameName(folder, infoFolder) && namedAs(name, gitInfoFiles)
}

func namedAs(part string, names []string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return SameName(part, name) })
}
