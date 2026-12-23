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
	HoldDeleteUnchecked = autopilotAsks + "it deletes files in a folder Zest couldn't look through in full for what git ignores"
	HoldIgnoreUnread    = autopilotAsks + "Zest can't read an ignore file in full, so it can't tell whether git ignores what this deletes"
	matchSteps          = 20
)

var rebuiltFolders = []string{
	"node_modules", "bower_components", "dist", "build", "out", "target", "coverage", "htmlcov",
	".next", ".nuxt", ".output", ".svelte-kit", ".turbo", ".vite", ".parcel-cache", ".cache", ".angular", ".nyc_output",
	"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".venv", "venv",
	".gradle", ".terraform", ".dart_tool", "DerivedData",
}

var rebuiltFiles = []string{".DS_Store", "Thumbs.db", "*.pyc", "*.pyo", "*.class", "*.o", "*.tsbuildinfo", ".eslintcache"}

type IgnoreFinding struct {
	Ignored bool
	Unread  string
}

type FolderVisit = func(rel string, entry fs.DirEntry, ignored func() IgnoreFinding) error

type FolderWalk func(folder string, effort *Effort, visit FolderVisit) (whole bool)

type deletesInside func(rel string, entry fs.DirEntry) (deleted, pruned bool)

func deletesAll(string, fs.DirEntry) (deleted, pruned bool) {
	return true, false
}

func (s Spot) removedHold(name string, args []string, call Call) string {
	var inside func(start string) deletesInside
	if removesFolders(name, args) {
		inside = func(string) deletesInside { return deletesAll }
	}
	return s.ignoredHold(operands(args), call, inside)
}

func removesFolders(name string, args []string) bool {
	return name == "rm" && slices.ContainsFunc(args, func(a string) bool {
		return shortened(a, "--recursive") || shortFlag(a, 'r', "") || shortFlag(a, 'R', "")
	})
}

func (s Spot) ignoredHold(paths []string, call Call, inside func(start string) deletesInside) string {
	if s.Ignored == nil {
		return ""
	}
	for _, written := range paths {
		if Unread(written) || call.AfterCd && !filepath.IsAbs(written) {
			continue
		}
		path := filepath.Clean(written)
		if !filepath.IsAbs(path) {
			path = filepath.Join(s.Root, path)
		}
		if rebuilt(s.Root, path) {
			continue
		}
		targets, whole := s.matches(path, call.Globs)
		for _, target := range targets {
			if !s.Effort.Spend(matchSteps) {
				return HoldExhausted
			}
			if len(targets) > 1 && !s.Effort.MayLook() {
				whole = false
				break
			}
			reached := s.deleted(target, written)
			root, inProject := s.projectOf(reached)
			if !inProject || rebuilt(root, reached) {
				continue
			}
			if !same(root, reached) {
				if hold := s.findingHold(s.Ignored(reached, s.Effort), written); hold != "" {
					return hold
				}
			}
			if inside == nil {
				continue
			}
			if hold := s.insideHold(s.matchedName(written, path, target), reached, inside(written)); hold != "" {
				return hold
			}
		}
		if !whole {
			return HoldOn(HoldDeleteUnchecked, Tilde(written, s.Places.Home))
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
	lost, found := "", IgnoreFinding{}
	whole := s.WalkFolder(folder, s.Effort, func(rel string, entry fs.DirEntry, ignored func() IgnoreFinding) error {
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
		finding := ignored()
		if finding == (IgnoreFinding{}) || slices.ContainsFunc(rebuiltFiles, func(pattern string) bool { return globMatches(pattern, entry.Name()) }) {
			return nil
		}
		if deleted, _ := reaches(rel, entry); !deleted {
			return nil
		}
		lost, found = rel, finding
		return fs.SkipAll
	})
	switch {
	case lost != "":
		return s.findingHold(found, path.Join(filepath.ToSlash(written), lost))
	case s.Effort.Spent():
		return HoldExhausted
	case !whole:
		return HoldOn(HoldDeleteUnchecked, Tilde(written, s.Places.Home))
	}
	return ""
}

func (s Spot) findingHold(found IgnoreFinding, written string) string {
	switch {
	case s.Effort.Spent():
		return HoldExhausted
	case found.Ignored:
		return HoldOn(HoldDeleteIgnored, Tilde(written, s.Places.Home))
	case found.Unread != "":
		return HoldOn(HoldIgnoreUnread, ShownEditPath(found.Unread, s.Root, s.Places.Home))
	}
	return ""
}

func (s Spot) matches(path string, settings GlobSettings) (targets []string, whole bool) {
	if !strings.ContainsAny(path, GlobChars) || s.Expand == nil {
		return []string{path}, true
	}
	found, whole := s.Expand(path, settings, s.Effort)
	return append([]string{path}, slices.DeleteFunc(found, func(target string) bool { return same(target, s.Root) })...), whole
}

func rebuilt(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(part string) bool { return slices.Contains(rebuiltFolders, part) })
}
