package domain

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	HoldChangeGit          = autopilotAsks + "it can change files inside a .git folder"
	HoldChangeGitUnchecked = autopilotAsks + "it changes the files it finds, and Zest couldn't look through the whole folder for a .git folder"

	gitObjects   = "objects"
	keepsContent = "touch"
)

var findPathTests = []string{"-path", "-ipath", "-wholename", "-iwholename", "-regex", "-iregex"}

type fileList struct {
	find  findCommand
	bare  bool
	keeps func(printed string) bool
}

func (l fileList) prints(path string) bool {
	if l.bare {
		path = strings.TrimPrefix(path, "./")
	}
	return l.keeps == nil || l.keeps(path)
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

func (s Spot) changedInGitHold(l fileList, call Call) string {
	if s.WalkFolder == nil || l.find.missesEveryGit(s.Effort) {
		return ""
	}
	for _, start := range l.find.entered() {
		if Unread(start) {
			continue
		}
		for _, folder := range s.foldersFrom(start, call) {
			places, whole := s.matches(folder, call.Globs)
			for _, place := range places {
				hold, seen := s.changedInGitUnder(l, s.matchedName(start, folder, place), place)
				if hold != "" {
					return hold
				}
				whole = whole && seen
			}
			if !whole {
				return HoldOn(HoldChangeGitUnchecked, Tilde(start, s.Places.Home))
			}
		}
	}
	return ""
}

func (f findCommand) missesEveryGit(effort *Effort) bool {
	return !slices.ContainsFunc(f.expr, func(word string) bool { return slices.Contains(findPathTests, word) }) && f.sparesGit(effort, ".", false)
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

func (s Spot) changedInGitUnder(l fileList, start, place string) (hold string, whole bool) {
	_, each := l.find.judged(s.Effort, start, true)
	base := strings.TrimRight(start, "/") + "/"
	whole = s.WalkFolder(s.deleted(place, start), s.Effort, func(rel string, entry fs.DirEntry, _ func() IgnoreFinding) error {
		if !s.Effort.Spend(1) {
			return fs.SkipAll
		}
		git := gitFolderIn(rel)
		if entry.IsDir() && (git == "" && rebuiltFolder(entry.Name()) || git != "" && entry.Name() == gitObjects) {
			return fs.SkipDir
		}
		walks, pruned := each(rel, entry)
		if git != "" && slices.ContainsFunc(walks, func(w findWalk) bool { return w.deletes }) && l.prints(base+rel) {
			hold = HoldOn(HoldChangeGit, Tilde(path.Join(filepath.ToSlash(start), git), s.Places.Home))
			return fs.SkipAll
		}
		if entry.IsDir() && pruned {
			return fs.SkipDir
		}
		return nil
	})
	if hold == "" && s.Effort.Spent() {
		hold = HoldExhausted
	}
	return hold, whole
}

func gitFolderIn(rel string) string {
	parts := strings.Split(rel, "/")
	at := slices.IndexFunc(parts, func(part string) bool { return SameName(part, ".git") })
	return strings.Join(parts[:at+1], "/")
}

func (s Spot) fedChangesHold(name string, args []string, call Call) string {
	placeholders := call.Replaced
	if len(placeholders) == 0 {
		placeholders = []string{foundPath}
		args = append(slices.Clone(args), foundPath)
	}
	if name == keepsContent {
		return ""
	}
	changes := false
	for target := range writeTargets(name, args) {
		bare := inputQuotes.Replace(Written(target))
		changes = changes || slices.ContainsFunc(placeholders, func(p string) bool { return strings.HasPrefix(bare, p) })
	}
	if !changes {
		return ""
	}
	list, known := s.listedFiles(call.Upstream)
	if !known {
		return ""
	}
	return s.changedInGitHold(list, call)
}
