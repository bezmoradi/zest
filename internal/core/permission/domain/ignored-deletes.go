package domain

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	HoldDeleteIgnored    = autopilotAsks + "it deletes what git ignores, which /undo can't bring back"
	HoldDeleteUnchecked  = autopilotAsks + "it deletes files in a folder Zest couldn't look through in full for what git ignores"
	HoldIgnoreUnread     = autopilotAsks + "Zest can't read an ignore file in full, so it can't tell whether git ignores what this deletes"
	HoldDeleteRepository = autopilotAsks + "it deletes a folder that is its own git repository, which /undo can't bring back"
	matchSteps           = 20
	eggInfo              = ".egg-info"
)

var rebuiltFolders = []string{
	"node_modules", "bower_components", "dist", "build", "out", "target", "coverage", "htmlcov",
	".next", ".nuxt", ".output", ".svelte-kit", ".turbo", ".vite", ".parcel-cache", ".cache", ".angular", ".nyc_output",
	"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".venv", "venv",
	".gradle", ".terraform", ".dart_tool", "DerivedData",
}

var rebuiltFiles = []string{".DS_Store", "Thumbs.db", "*.pyc", "*.pyo", "*.class", "*.o", "*.tsbuildinfo", ".eslintcache"}

func rebuiltFolder(name string) bool {
	return slices.Contains(rebuiltFolders, name) || strings.HasSuffix(name, eggInfo)
}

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

func (s Spot) removedHold(paths []string, folders bool, call Call) string {
	var inside func(start string) deletesInside
	if folders {
		inside = func(string) deletesInside { return deletesAll }
	}
	return s.ignoredHold(paths, call, inside)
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
		path := s.absolute(written)
		if s.rebuilt(s.Root, path) {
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
			if !inProject || s.rebuilt(root, reached) {
				continue
			}
			name := s.matchedName(written, path, target)
			if (inside != nil || SameName(filepath.Base(reached), ".git")) && s.inRepository(root, reached) {
				return HoldOn(HoldDeleteRepository, Tilde(name, s.Places.Home))
			}
			if !same(root, reached) {
				if hold := s.findingHold(s.Ignored(reached, s.Effort), written); hold != "" {
					return hold
				}
			}
			if inside == nil {
				continue
			}
			if hold := s.insideHold(name, reached, inside(written)); hold != "" {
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
	if entersFolder(written) {
		target += "/"
	}
	if filepath.IsAbs(written) {
		return target
	}
	return strings.TrimPrefix(target, strings.TrimSuffix(s.Root, "/")+"/")
}

func (s Spot) insideHold(written, folder string, reaches deletesInside) string {
	if s.WalkFolder == nil {
		return ""
	}
	lost, repository, found := "", "", IgnoreFinding{}
	whole := s.WalkFolder(folder, s.Effort, func(rel string, entry fs.DirEntry, ignored func() IgnoreFinding) error {
		if !s.Effort.Spend(1) {
			return fs.SkipAll
		}
		if SameName(entry.Name(), ".git") {
			if deleted, _ := reaches(rel, entry); deleted && !s.isRoot(path.Join(folder, path.Dir(rel))) {
				repository = path.Dir(rel)
				return fs.SkipAll
			}
			return fs.SkipDir
		}
		if entry.IsDir() {
			if rebuiltFolder(entry.Name()) {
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
	case repository != "":
		return HoldOn(HoldDeleteRepository, Tilde(cleanedPath(path.Join(filepath.ToSlash(written), repository)), s.Places.Home))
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
	named := s.Exists != nil && !strings.ContainsAny(filepath.Base(path), GlobChars)
	found = slices.DeleteFunc(found, func(target string) bool {
		if named && !s.Effort.MayLook() {
			named, whole = false, false
		}
		return same(target, s.Root) || named && !s.Exists(target)
	})
	return append([]string{path}, found...), whole
}

func (s Spot) rebuilt(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	last := len(parts) - 1
	return slices.ContainsFunc(parts[:last], rebuiltFolder) || slices.Contains(rebuiltFolders, parts[last]) || strings.HasSuffix(parts[last], eggInfo) && s.IsFolder != nil && s.IsFolder(path)
}

func (s Spot) isRoot(folder string) bool {
	return same(folder, s.Root) || s.RealRoot != "" && same(folder, s.RealRoot)
}

func (s Spot) inRepository(root, reached string) bool {
	rel, err := filepath.Rel(root, reached)
	if err != nil || s.Exists == nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	at := slices.IndexFunc(parts, func(part string) bool { return SameName(part, ".git") })
	return at > 0 && s.Exists(filepath.Join(root, filepath.Join(parts[:at+1]...)))
}

func (s Spot) syncedHold(args []string, call Call) string {
	if syncPreviews(args) {
		return ""
	}
	taken, emptied := synced(args)
	kept := excludedFromSync(args)
	inside := func(string) deletesInside {
		return func(rel string, entry fs.DirEntry) (deleted, pruned bool) {
			spared := s.Effort.Spend(1+len(kept)/matchSteps) && excludes(kept, rel, entry)
			return !spared, spared
		}
	}
	if hold := s.onlyRepositories().ignoredHold(taken, call, inside); hold != "" || emptied == "" || onOtherMachine(emptied) {
		return hold
	}
	return s.ignoredHold([]string{emptied}, call, inside)
}

func (s Spot) onlyRepositories() Spot {
	s.Ignored = func(string, *Effort) IgnoreFinding { return IgnoreFinding{} }
	if walk := s.WalkFolder; walk != nil {
		s.WalkFolder = func(folder string, effort *Effort, visit FolderVisit) bool {
			return walk(folder, effort, func(rel string, entry fs.DirEntry, _ func() IgnoreFinding) error {
				return visit(rel, entry, func() IgnoreFinding { return IgnoreFinding{} })
			})
		}
	}
	return s
}
