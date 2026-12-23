package domain

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	HoldDeleteIgnored   = autopilotAsks + "it deletes what git ignores, which /undo can't bring back"
	HoldDeleteUnchecked = autopilotAsks + "it deletes a folder too big for Zest to check for files git ignores"
)

var rebuiltFolders = []string{
	"node_modules", "bower_components", "dist", "build", "out", "target", "coverage", "htmlcov",
	".next", ".nuxt", ".output", ".svelte-kit", ".turbo", ".vite", ".parcel-cache", ".cache", ".angular", ".nyc_output",
	"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".venv", "venv",
	".gradle", ".terraform", ".dart_tool", "DerivedData",
}

var rebuiltFiles = []string{".DS_Store", "Thumbs.db", "*.pyc", "*.pyo", "*.class", "*.o", "*.tsbuildinfo", ".eslintcache"}

type FolderWalk func(folder string, visit func(rel string, entry fs.DirEntry, ignored func() bool) error) (whole bool)

type deletesInside func(rel string, entry fs.DirEntry) (deleted, pruned bool)

func deletesAll(string, fs.DirEntry) (deleted, pruned bool) {
	return true, false
}

func (s Spot) removedHold(name string, args []string) string {
	var inside func(start string) deletesInside
	if removesFolders(name, args) {
		inside = func(string) deletesInside { return deletesAll }
	}
	return s.ignoredHold(operands(args), inside)
}

func removesFolders(name string, args []string) bool {
	return name == "rm" && slices.ContainsFunc(args, func(a string) bool {
		return shortened(a, "--recursive") || shortFlag(a, 'r', "") || shortFlag(a, 'R', "")
	})
}

func (s Spot) ignoredHold(paths []string, inside func(start string) deletesInside) string {
	if s.Ignored == nil {
		return ""
	}
	for _, written := range paths {
		if Unread(written) {
			continue
		}
		path := filepath.Clean(written)
		if !filepath.IsAbs(path) {
			path = filepath.Join(s.Root, path)
		}
		if rebuilt(s.Root, path) {
			continue
		}
		for _, target := range matches(path) {
			if !s.Effort.Spend(deleteSteps) {
				return HoldExhausted
			}
			reached := s.deleted(target, written)
			root, inProject := s.projectOf(reached)
			if !inProject || rebuilt(root, reached) {
				continue
			}
			if !same(root, reached) && s.Ignored(reached) {
				return HoldOn(HoldDeleteIgnored, Tilde(written, s.Places.Home))
			}
			if inside == nil {
				continue
			}
			if hold := s.insideHold(s.matchedName(written, path, target), reached, inside(written)); hold != "" {
				return hold
			}
		}
	}
	return ""
}

func (s Spot) matchedName(written, path, target string) string {
	if target == path {
		return written
	}
	if rel, err := filepath.Rel(s.Root, target); err == nil && !filepath.IsAbs(written) {
		return rel
	}
	return target
}

func (s Spot) insideHold(written, folder string, reaches deletesInside) string {
	if s.WalkFolder == nil {
		return ""
	}
	lost := ""
	whole := s.WalkFolder(folder, func(rel string, entry fs.DirEntry, ignored func() bool) error {
		if !s.Effort.Spend(1) {
			return fs.SkipAll
		}
		if entry.IsDir() {
			if slices.Contains(rebuiltFolders, entry.Name()) || SameName(entry.Name(), ".git") {
				return fs.SkipDir
			}
			if _, pruned := reaches(rel, entry); pruned {
				return fs.SkipDir
			}
			return nil
		}
		if !ignored() || slices.ContainsFunc(rebuiltFiles, func(pattern string) bool { return globMatches(pattern, entry.Name()) }) {
			return nil
		}
		if deleted, _ := reaches(rel, entry); !deleted {
			return nil
		}
		lost = rel
		return fs.SkipAll
	})
	switch {
	case lost != "":
		return HoldOn(HoldDeleteIgnored, Tilde(path.Join(filepath.ToSlash(written), lost), s.Places.Home))
	case s.Effort.Spent():
		return HoldExhausted
	case !whole:
		return HoldOn(HoldDeleteUnchecked, Tilde(written, s.Places.Home))
	}
	return ""
}

func matches(path string) []string {
	if !strings.ContainsAny(path, globChars) {
		return []string{path}
	}
	found, err := filepath.Glob(path)
	if err != nil || len(found) == 0 {
		return []string{path}
	}
	if strings.HasPrefix(filepath.Base(path), ".") {
		return found
	}
	return slices.DeleteFunc(found, func(f string) bool { return strings.HasPrefix(filepath.Base(f), ".") })
}

func rebuilt(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(part string) bool { return slices.Contains(rebuiltFolders, part) })
}
