package domain

import (
	"cmp"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	matchSteps = 20
	eggInfo    = ".egg-info"
)

var (
	HoldDeleteIgnored    = asks.NoUndo.Reason("it deletes what git ignores, which `/undo` can't bring back")
	HoldDeleteUnchecked  = asks.NoUndo.Reason("it deletes files in a folder Zest couldn't look through in full for what git ignores")
	HoldIgnoreUnread     = asks.NoUndo.Reason("Zest can't read an ignore file in full, so it can't tell whether git ignores what this deletes")
	HoldDeleteRepository = asks.NoUndo.Reason("it deletes a folder that is its own git repository, which `/undo` can't bring back")
	HoldDeleteCommits    = asks.NoUndo.Reason("it deletes several files a git repository inside the project needs, which `/undo` can't bring back")
)

var lostInProject = []asks.Reason{HoldDeleteIgnored, HoldDeleteRepository}

var rebuiltFolders = []string{
	"node_modules", "bower_components", "dist", "build", "out", "target", "coverage", "htmlcov",
	".next", ".nuxt", ".output", ".svelte-kit", ".turbo", ".vite", ".parcel-cache", ".cache", ".angular", ".nyc_output",
	"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".venv", "venv",
	".gradle", ".terraform", ".dart_tool", "DerivedData",
}

var rebuiltFiles = []string{".DS_Store", "Thumbs.db", "*.pyc", "*.pyo", "*.class", "*.o", "*.tsbuildinfo", ".eslintcache"}

var gitKeepsCommitsIn = []string{"HEAD", "logs", "modules", gitObjects, "packed-refs", "refs", "reftable", "shallow"}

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

func (s Spot) removedHold(paths []string, folders bool, call Call) Hold {
	var inside func(start string) deletesInside
	if folders {
		inside = func(string) deletesInside { return deletesAll }
	}
	return s.ignoredHold(paths, call, inside)
}

func removesFolders(name string, args []string) bool {
	return slices.Contains(trashPrograms, name) || (name == "rm" || name == "srm") && slices.ContainsFunc(args, func(a string) bool {
		return shortened(a, "--recursive") || shortFlag(a, 'r', "") || shortFlag(a, 'R', "")
	})
}

func (s Spot) ignoredHold(paths []string, call Call, inside func(start string) deletesInside) Hold {
	if s.Ignored == nil || !slices.ContainsFunc(lostInProject, func(reason asks.Reason) bool { return s.Kinds.Has(s.worded(reason).Kind()) }) {
		return Hold{}
	}
	taken := takenFromRepository{files: map[string]bool{}}
	for _, written := range paths {
		if Unread(written) || call.leavesStart(written) && s.Kinds.Has(HoldDeleteAfterCd.Kind()) {
			continue
		}
		for _, path := range s.deletedAt(written, call) {
			if hold := s.ignoredAtHold(path, written, call, inside, &taken); hold.Asks() {
				return hold
			}
		}
	}
	return Hold{}
}

type takenFromRepository struct {
	files  map[string]bool
	needed string
}

func (s Spot) ignoredAtHold(path, written string, call Call, inside func(start string) deletesInside, taken *takenFromRepository) Hold {
	targets, whole := s.matches(path, call.Globs)
	judged := judgedFolder{}
	for _, target := range targets {
		if !s.Effort.Spend(matchSteps) {
			return s.ExhaustedHold()
		}
		if len(targets) > 1 && !s.Effort.MayLook(target) {
			whole = false
			break
		}
		if beside, shares := s.besideJudged(judged, target, inside != nil); shares {
			finding := s.Ignored(beside, s.Effort)
			if hold := s.findingHold(finding, matching(written, s.matchedName(written, path, target))); hold.Asks() {
				return hold
			}
			continue
		}
		reached := s.deleted(target, written)
		root, inProject := s.projectOf(reached)
		if !inProject || s.rebuilt(root, reached) {
			continue
		}
		name := s.matchedName(written, path, target)
		below, inRepository := s.inRepository(root, reached)
		if inRepository {
			if inside != nil || SameName(filepath.Base(reached), ".git") {
				if hold := s.hold(HoldDeleteRepository, Tilde(name, s.Places.Home)); hold.Asks() {
					return hold
				}
			}
			if s.Exists(reached) && (s.IsFolder == nil || !s.IsFolder(reached)) {
				taken.files[reached] = true
				if keepsCommits(below) {
					taken.needed = cmp.Or(taken.needed, name)
				}
			}
			if len(taken.files) > 1 && taken.needed != "" {
				if hold := s.hold(HoldDeleteCommits, Tilde(taken.needed, s.Places.Home)); hold.Asks() {
					return hold
				}
			}
		}
		if !same(root, reached) {
			if hold := s.findingHold(s.Ignored(reached, s.Effort), matching(written, name)); hold.Asks() {
				return hold
			}
		}
		if inside != nil {
			if hold := s.insideHold(name, reached, inside(written)); hold.Asks() {
				return hold
			}
		}
		if real := filepath.Dir(reached); len(targets) > 1 && target != path && !entersFolder(written) && !inRepository && within(real, root) {
			judged = judgedFolder{written: filepath.Dir(target), real: real}
		}
	}
	if whole {
		return Hold{}
	}
	return s.hold(HoldDeleteUnchecked, Tilde(written, s.Places.Home))
}

type judgedFolder struct {
	written, real string
}

func (s Spot) besideJudged(folder judgedFolder, target string, takesFolders bool) (reached string, shares bool) {
	name, below := strings.CutPrefix(target, folder.written+"/")
	if folder.written == "" || !below || strings.Contains(name, "/") || s.Exists == nil || s.IsFolder == nil {
		return "", false
	}
	reached = folder.real + "/" + name
	return reached, !SameName(name, ".git") && !rebuiltFolder(name) && !s.Exists(reached+"/"+headFile) && (!takesFolders || !s.IsFolder(reached))
}

func matching(written, name string) string {
	if name == written {
		return written
	}
	return written + ", which matches " + name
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

func (s Spot) insideHold(written, folder string, reaches deletesInside) Hold {
	if s.WalkFolder == nil {
		return Hold{}
	}
	lost, repository, found := "", "", IgnoreFinding{}
	repositories := repositoryWalk{places: s.Places, folder: folder}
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
		if at, below, inRepository := repositories.meets(rel, entry); inRepository && keepsCommits(below) {
			if deleted, _ := reaches(rel, entry); deleted {
				repository = at
				return fs.SkipAll
			}
		}
		if entry.IsDir() {
			if !s.countsRebuilt && rebuiltFolder(entry.Name()) {
				return fs.SkipDir
			}
			if _, pruned := reaches(rel, entry); pruned {
				return fs.SkipDir
			}
			return nil
		}
		finding := ignored()
		if finding == (IgnoreFinding{}) || !s.countsRebuilt && slices.ContainsFunc(rebuiltFiles, func(pattern string) bool { return globMatches(pattern, entry.Name()) }) {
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
		return s.hold(HoldDeleteRepository, Tilde(cleanedPath(path.Join(filepath.ToSlash(written), repository)), s.Places.Home))
	case lost != "":
		return s.findingHold(found, path.Join(filepath.ToSlash(written), lost))
	case s.Effort.Spent():
		return s.ExhaustedHold()
	case !whole:
		return s.hold(HoldDeleteUnchecked, Tilde(written, s.Places.Home))
	}
	return Hold{}
}

func (s Spot) findingHold(found IgnoreFinding, written string) Hold {
	switch {
	case s.Effort.Spent():
		return s.ExhaustedHold()
	case found.Ignored:
		return s.hold(HoldDeleteIgnored, Tilde(written, s.Places.Home))
	case found.Unread != "":
		return s.hold(HoldIgnoreUnread, ShownEditPath(found.Unread, s.Root, s.Places.Home))
	}
	return Hold{}
}

func (s Spot) matches(path string, settings GlobSettings) (targets []string, whole bool) {
	if !strings.ContainsAny(path, GlobChars) || s.Expand == nil {
		return []string{path}, true
	}
	found, whole := s.Expand(path, settings, s.Effort)
	root := foldedPath(s.Root)
	named := s.Exists != nil && !strings.ContainsAny(filepath.Base(path), GlobChars)
	found = slices.DeleteFunc(found, func(target string) bool {
		if named && !s.Effort.MayLook(target) {
			named, whole = false, false
		}
		return !namedBelow(target, s.Root) && foldedPath(target) == root || named && !s.Exists(target)
	})
	return append([]string{path}, found...), whole
}

func (s Spot) rebuilt(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || s.countsRebuilt {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	last := len(parts) - 1
	return slices.ContainsFunc(parts[:last], rebuiltFolder) || slices.Contains(rebuiltFolders, parts[last]) || strings.HasSuffix(parts[last], eggInfo) && s.IsFolder != nil && s.IsFolder(path)
}

func (s Spot) isRoot(folder string) bool {
	return same(folder, s.Root) || s.RealRoot != "" && same(folder, s.RealRoot)
}

func (s Spot) inRepository(root, reached string) (below string, inside bool) {
	rel, err := filepath.Rel(root, reached)
	if err != nil || s.Exists == nil {
		return "", false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	at := slices.IndexFunc(parts, func(part string) bool { return SameName(part, ".git") })
	if at > 0 && s.Exists(filepath.Join(root, filepath.Join(parts[:at+1]...))) {
		return path.Join(parts[at+1:]...), true
	}
	if at >= 0 || rel == "." || s.Places.IsRepository == nil {
		return "", false
	}
	for i := range parts {
		folder := filepath.Join(root, filepath.Join(parts[:i+1]...))
		if (s.HoldsNothing == nil || !s.HoldsNothing(folder)) && s.Exists(filepath.Join(folder, headFile)) && s.Places.IsRepository(folder) {
			return path.Join(parts[i+1:]...), true
		}
	}
	return "", false
}

func keepsCommits(below string) bool {
	top, _, _ := strings.Cut(below, "/")
	return slices.ContainsFunc(gitKeepsCommitsIn, func(name string) bool { return SameName(top, name) })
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
