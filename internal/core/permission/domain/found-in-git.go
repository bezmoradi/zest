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
	gitObjects   = "objects"
	keepsContent = "touch"
)

var (
	HoldChangeGit          = asks.GitHooks.Reason("it can change files inside a .git folder")
	HoldChangeGitUnchecked = asks.GitHooks.Reason("it changes the files it finds, and Zest couldn't look through the whole folder for a .git folder")
)

var findPathTests = []string{"-path", "-ipath", "-wholename", "-iwholename", "-regex", "-iregex"}

type fileList struct {
	find     findCommand
	bare     bool
	either   bool
	absolute bool
	unclear  bool
	keeps    func(printed string) bool
}

func (l fileList) prints(path string) bool {
	trimmed := strings.TrimPrefix(path, "./")
	if l.bare {
		path = trimmed
	}
	return l.keeps == nil || l.keeps(path) || l.either && l.keeps(trimmed)
}

func (s Spot) changesRun(started map[int]Reached) map[int][]removal {
	runs := map[int][]removal{}
	for i, reached := range started {
		targets := s.writtenWhereFound(reached, keepsContent)
		if len(targets) == 0 {
			continue
		}
		below := slices.ContainsFunc(targets, func(target string) bool { return inputQuotes.Replace(Written(target)) != foundPath })
		runs[i] = []removal{{folders: below}}
	}
	return runs
}

func (s Spot) changedInGitHold(l fileList, call Call) Hold {
	if s.WalkFolder == nil || !l.find.links && !s.Kinds.Has(HoldChangeGit.Kind()) {
		return Hold{}
	}
	missesDeeper := l.find.missesEveryGit(s.Effort)
	for _, start := range l.find.entered() {
		if Unread(start) {
			continue
		}
		folders := s.foldersFrom(start, call)
		if missesDeeper && !slices.ContainsFunc(folders, func(folder string) bool { return s.gitAround(start, folder) != "" }) {
			continue
		}
		for _, folder := range folders {
			places, whole := s.matches(folder, call.Globs)
			for _, place := range places {
				hold, seen := s.changedInGitUnder(l, s.matchedName(start, folder, place), place, call)
				if hold.Asks() {
					return hold
				}
				whole = whole && seen
			}
			if !whole {
				if hold := s.hold(HoldChangeGitUnchecked, Tilde(start, s.Places.Home)); hold.Asks() {
					return hold
				}
			}
		}
	}
	return Hold{}
}

func (f findCommand) missesEveryGit(effort *Effort) bool {
	return !f.links && !slices.ContainsFunc(f.expr, func(word string) bool { return slices.Contains(findPathTests, word) }) && f.sparesGit(effort, ".", false)
}

func (s Spot) foldersFrom(start string, call Call) []string {
	if filepath.IsAbs(start) || !call.AfterCd || len(call.Folders) == 0 {
		return []string{s.absolute(start)}
	}
	var inside, outside []string
	for _, folder := range call.Folders {
		place := s.absolute(filepath.Join(folder, start))
		if _, inProject := s.projectOf(place); inProject {
			inside = append(inside, place)
			continue
		}
		outside = append(outside, place)
	}
	if len(inside) > 0 {
		return inside
	}
	return outside
}

func (s Spot) changedInGitUnder(l fileList, start, place string, call Call) (hold Hold, whole bool) {
	itself, each := l.find.judged(s.Effort, start, s.IsFolder == nil || s.IsFolder(s.deleted(place, start)))
	startsIn := s.gitAround(start, s.deleted(place, start))
	if startsIn != "" && itself.deletes && l.prints(start) {
		if hold = s.hold(HoldChangeGit, Tilde(startsIn, s.Places.Home)); hold.Asks() {
			return hold, true
		}
	}
	base := strings.TrimRight(start, "/") + "/"
	entered := map[string]bool{}
	var walk func(folder, above, inGit string) bool
	walk = func(folder, above, inGit string) bool {
		entered[folder] = true
		linked := true
		repositories := repositoryWalk{places: s.Places, folder: folder}
		whole := s.WalkFolder(folder, s.Effort, func(rel string, entry fs.DirEntry, _ func() IgnoreFinding) error {
			if !s.Effort.Spend(1) {
				return fs.SkipAll
			}
			git := inGit
			if within := gitFolderIn(rel); git == "" && within != "" {
				git = above + within
			}
			if at, _, inside := repositories.meets(rel, entry); git == "" && inside {
				git = above + at
			}
			if entry.IsDir() && (git == "" && rebuiltFolder(entry.Name()) || git != "" && entry.Name() == gitObjects) {
				return fs.SkipDir
			}
			name := above + rel
			walks, pruned := each(name, entry)
			if git != "" && slices.ContainsFunc(walks, func(w findWalk) bool { return w.deletes }) && l.prints(base+name) {
				if hold = s.hold(HoldChangeGit, Tilde(cmp.Or(startsIn, path.Join(filepath.ToSlash(start), git)), s.Places.Home)); hold.Asks() {
					return fs.SkipAll
				}
			}
			if entry.IsDir() && pruned {
				return fs.SkipDir
			}
			if real, leads := s.linkedFolder(l, path.Join(filepath.ToSlash(folder), rel), entry); leads && !pruned && !entered[real] {
				if hold = s.writesHold(slices.Values([]string{base + name}), call); !hold.Asks() {
					hold = s.aboveHold(base+name, call)
				}
				if !hold.Asks() {
					linked = walk(real, name+"/", cmp.Or(git, gitOf(real, name))) && linked
				}
				if hold.Asks() {
					return fs.SkipAll
				}
			}
			return nil
		})
		return whole && linked
	}
	whole = walk(s.deleted(place, start), "", startsIn)
	if !hold.Asks() {
		hold = s.ExhaustedHold()
	}
	return hold, whole
}

func (s Spot) gitAround(start, place string) string {
	if git := gitFolderIn(filepath.ToSlash(start)); git != "" {
		return git
	}
	if root, inProject := s.projectOf(place); inProject {
		if _, inside := s.inRepository(root, place); inside {
			return path.Clean(filepath.ToSlash(start))
		}
	}
	return ""
}

func (s Spot) linkedFolder(l fileList, link string, entry fs.DirEntry) (real string, leads bool) {
	if !l.find.links || entry.Type() != fs.ModeSymlink || s.onDisk == nil || s.IsFolder == nil || rebuiltFolder(entry.Name()) || !s.Effort.Spend(matchSteps) {
		return "", false
	}
	real, leads = s.RealPath(link)
	return real, leads && s.IsFolder(real)
}

func gitOf(folder, name string) string {
	if gitFolderIn(filepath.ToSlash(folder)) == "" {
		return ""
	}
	return name
}

func gitFolderIn(rel string) string {
	parts := strings.Split(rel, "/")
	at := slices.IndexFunc(parts, func(part string) bool { return SameName(part, ".git") })
	return strings.Join(parts[:at+1], "/")
}
