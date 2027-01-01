package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	gitDirOption      = "--git-dir"
	gitFolderVariable = "GIT_DIR"
	gitCleans         = "clean"
	gitRemoves        = "rm"
	gitMergesFile     = "merge-file"
	gitTrees          = "worktree"
	gitPathsFrom      = "--pathspec-from-file"
	pathspecStart     = ":"
	pathspecOpens     = "("
	pathspecMarks     = "!^/"
)

var (
	gitTreeWriters = []string{
		"am", "apply", "bisect", "checkout", "checkout-index", "cherry-pick", "filter-branch", "merge", "merge-index", "merge-octopus", "merge-one-file", "merge-recursive", "merge-recursive-ours",
		"merge-recursive-theirs", "merge-resolve", "merge-subtree", "mergetool", "pull", "quiltimport", "rebase", "rerere", "restore", "revert", "sparse-checkout", "stash", "submodule", "switch",
	}
	gitTreeVerbs = map[string][]string{"lfs": {"checkout", "migrate", "pull"}, "subtree": {"add", "merge", "pull"}}
	gitTreeReads = map[string][]string{
		"bisect":          {"", "help", "log", "terms", "view", "visualize"},
		"rerere":          {"clear", "diff", "forget", "gc", "remaining", "status"},
		"sparse-checkout": {"", "check-rules", "list"},
		"stash":           {"clear", "create", "drop", "list", "show", "store"},
		"submodule":       {"", "foreach", "init", "status", "summary", "sync"},
	}
	gitTreeResets = []string{"--hard", "--keep", "--merge"}
	gitDryRuns    = []string{gitCleans, moveProgram, "quiltimport", "read-tree", gitRemoves}
)

type workingTrees struct {
	folders []string
	unknown bool
	from    string
}

func (s Spot) gitTreeHold(sub string, own []gitOption, given gitWords, call Call) Hold {
	if slices.Contains(gitDryRuns, sub) && given.keeps("-n", "--dry-run") {
		return Hold{}
	}
	if sub == moveProgram {
		moving := s.ofGit(call)
		s = s.replacingLinks(moveProgram, moving.Words[1:], moving)
	}
	trees := s.workingTrees(own, call)
	plain := func(hold Hold) Hold { return hold }
	switch {
	case sub == gitCleans:
		if hold := s.cleanedHold(trees); hold.Asks() {
			return hold
		}
		return s.gitGoneHold(given.operands, trees, call, s.pathspecPlaces, plain)
	case sub == gitRemoves && !given.keeps("--cached"):
		names := given.operands
		for _, list := range given.given(gitPathsFrom) {
			names = append(names, UnreadWord(list.name))
		}
		return s.gitGoneHold(names, trees, call, s.pathspecPlaces, plain)
	case sub == moveProgram && len(given.operands) > 1:
		sources, target := given.operands[:len(given.operands)-1], given.operands[len(given.operands)-1]
		if hold := s.gitGoneHold(sources, trees, call, s.entryPlaces, asMove); hold.Asks() {
			return hold
		}
		return s.arrivesHold(target, sources, trees, call)
	case sub == gitTrees && len(given.operands) > 1:
		tree := given.operands[1:2]
		switch given.operands[0] {
		case "remove":
			return s.gitGoneHold(tree, trees, call, s.treePlaces, plain)
		case "move":
			return s.gitGoneHold(tree, trees, call, s.treePlaces, asMove)
		}
	case changesGitTree(sub, given):
		for _, folder := range slices.Clone(trees.folders) {
			if top, found := s.repositoryTop(folder); found {
				trees.folders = append(trees.folders, top)
			}
		}
		if s.holdOwn(trees) {
			return s.hold(HoldWriteOwn, "")
		}
	}
	return Hold{}
}

func (s Spot) cleanedHold(trees workingTrees) Hold {
	if hold := s.goneHold(trees.folders); hold.Asks() {
		return hold
	}
	if trees.unknown {
		return s.hold(HoldDeleteAfterCd, "")
	}
	return Hold{}
}

func (s Spot) goneHold(places []string) Hold {
	if slices.ContainsFunc(places, s.outsideProject) {
		if hold := s.hold(HoldDeleteOutside, ""); hold.Asks() {
			return hold
		}
	}
	if slices.ContainsFunc(places, s.ownPlaces().touchOwn) {
		return s.hold(HoldDeleteOwn, "")
	}
	return Hold{}
}

func (s Spot) gitGoneHold(names []string, trees workingTrees, call Call, find func(name string, trees workingTrees, call Call) []string, worded func(Hold) Hold) Hold {
	for _, name := range names {
		if !s.Effort.Spend(deleteSteps) {
			return s.ExhaustedHold()
		}
		if path, home := InHome(name, s.Places.Home); home {
			name = path
		}
		places := []string(nil)
		if !Unread(name) {
			places = find(name, trees, call)
		}
		if hold := s.goneHold(places); hold.Asks() {
			return worded(hold)
		}
		if len(places) == 0 {
			reason := HoldDeleteUnread
			if added(name) {
				reason = HoldDeleteInput
			}
			if hold := s.hold(reason, ""); hold.Asks() {
				return worded(hold)
			}
			if s.holdOwn(trees) {
				return worded(s.hold(HoldMayDeleteOwn, ""))
			}
			continue
		}
		if trees.unknown && !filepath.IsAbs(name) {
			if hold := s.hold(HoldDeleteAfterCd, ""); hold.Asks() {
				return worded(hold)
			}
		}
	}
	return Hold{}
}

func (s Spot) arrivesHold(target string, sources []string, trees workingTrees, call Call) Hold {
	if path, home := InHome(target, s.Places.Home); home {
		target = path
	}
	if Unread(target) {
		if s.holdOwn(trees) {
			return s.hold(HoldMayWriteOwn, "")
		}
		return Hold{}
	}
	arrives := s.gitPlaces(target, trees, call)
	for _, source := range sources {
		arrives = append(arrives, s.gitPlaces(filepath.Join(target, filepath.Base(Written(source))), trees, call)...)
	}
	if slices.ContainsFunc(arrives, s.ownPlaces().OwnFolder) {
		return s.hold(HoldWriteOwn, "")
	}
	return Hold{}
}

func (s Spot) gitPlaces(name string, trees workingTrees, call Call) []string {
	return s.withReal(s.writtenPlaces(name, trees, call))
}

func (s Spot) entryPlaces(name string, trees workingTrees, call Call) []string {
	written := s.writtenPlaces(name, trees, call)
	if strings.HasSuffix(name, "/") {
		return s.withReal(written)
	}
	var out []string
	for _, path := range written {
		places, _ := s.reaches(path, false)
		out = append(out, places...)
	}
	return out
}

func (s Spot) writtenPlaces(name string, trees workingTrees, call Call) []string {
	if trees.from == "" || filepath.IsAbs(name) {
		return append(s.paths(call.Place, name), s.paths(Place{AfterCd: true, Folders: trees.folders}, name)...)
	}
	var out []string
	for _, folder := range append([]string{trees.from}, trees.folders...) {
		out = append(out, s.paths(Place{}, folder+"/"+name)...)
	}
	return out
}

func (s Spot) pathspecPlaces(name string, trees workingTrees, call Call) []string {
	name, fromTop, known := readPathspec(name)
	switch {
	case !known:
		return nil
	case !fromTop:
		return s.entryPlaces(name, trees, call)
	}
	var out []string
	for _, folder := range trees.folders {
		top, found := s.repositoryTop(folder)
		if !found {
			return nil
		}
		out = append(out, s.withReal([]string{filepath.Join(top, name)})...)
	}
	return out
}

func (s Spot) treePlaces(name string, trees workingTrees, call Call) []string {
	places := s.gitPlaces(name, trees, call)
	byItsEnd := !filepath.IsAbs(name) && !climbs(name) && !strings.HasPrefix(name, "./")
	if byItsEnd && !slices.ContainsFunc(places, s.isRepositoryTop) && !s.addsTree(name) {
		return nil
	}
	return places
}

func (s Spot) addsTree(name string) bool {
	return s.Whole.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(c Call) bool {
			return slices.Contains(c.Words, gitTrees) && slices.Contains(c.Words, addCommand) && slices.Contains(c.Words, name)
		})
	})
}

func readPathspec(word string) (path string, fromTop, known bool) {
	rest, magic := strings.CutPrefix(word, pathspecStart)
	if !magic {
		return word, false, true
	}
	var top, exclude bool
	if long, opens := strings.CutPrefix(rest, pathspecOpens); opens {
		words, after, closed := strings.Cut(long, ")")
		if !closed {
			return "", false, false
		}
		names := strings.Split(words, ",")
		path, top, exclude = after, slices.Contains(names, "top"), slices.Contains(names, "exclude")
	} else {
		path = strings.TrimLeft(rest, pathspecMarks)
		marks := rest[:len(rest)-len(path)]
		path = strings.TrimPrefix(path, pathspecStart)
		top, exclude = strings.Contains(marks, "/"), strings.ContainsAny(marks, "!^")
	}
	if exclude {
		return currentFolder, false, true
	}
	return path, top, true
}

func (s Spot) isRepositoryTop(folder string) bool {
	return s.Exists != nil && s.Exists(filepath.Join(folder, gitFolderName))
}

func (s Spot) repositoryTop(folder string) (string, bool) {
	for s.Effort.Spend(1) {
		if s.isRepositoryTop(folder) {
			return folder, true
		}
		above := filepath.Dir(folder)
		if above == folder {
			break
		}
		folder = above
	}
	return "", false
}

func (s Spot) holdOwn(trees workingTrees) bool {
	ours := s.ownPlaces()
	return slices.ContainsFunc(trees.folders, func(folder string) bool {
		return ours.OwnFolder(folder) || s.outsideProject(folder) && ours.touchOwn(folder)
	})
}

func changesGitTree(sub string, given gitWords) bool {
	verb := wordAt(given.operands, 0)
	switch sub {
	case "apply":
		return !onlyChecksPatch(given)
	case "read-tree":
		return given.has("-u")
	case "reset":
		return given.has(gitTreeResets...)
	case "restore":
		return !given.has("-S", "--staged") || given.has("-W", "--worktree")
	}
	if slices.Contains(gitTreeVerbs[sub], verb) || gitTreeVerbs[sub] != nil && Unread(verb) {
		return true
	}
	return slices.Contains(gitTreeWriters, sub) && !slices.Contains(gitTreeReads[sub], verb)
}

func (s Spot) workingTrees(own []gitOption, call Call) workingTrees {
	named := slices.Concat([]string{currentFolder}, call.Values.WorkTrees(), call.Values.Assigned(gitFolderVariable))
	for _, option := range own {
		if option.name == workTreeFlag || option.name == gitDirOption {
			named = append(named, option.value)
		}
	}
	out := workingTrees{unknown: call.Astray || call.Lost, from: onlyGitFolder(own, call.Place)}
	for _, name := range named {
		if Unread(name) {
			path, ok := InHome(name, s.Places.Home)
			if !ok {
				out.unknown = true
				continue
			}
			name = path
		}
		places := s.paths(call.Place, name)
		if out.from != "" && !filepath.IsAbs(name) {
			places = s.paths(Place{}, out.from+"/"+name)
		}
		out.folders = append(out.folders, s.withReal(places)...)
	}
	return out
}

func onlyGitFolder(own []gitOption, place Place) string {
	named := 0
	for _, option := range own {
		if option.name == gitFolderFlag {
			named++
		}
	}
	if named != 1 || len(place.Folders) != 1 || place.Lost || place.Guessed || place.Astray || place.Unseen {
		return ""
	}
	return place.Folders[0]
}

func (s Spot) outsideProject(folder string) bool {
	_, inside := s.projectOf(folder)
	return !inside && !s.inTemp(folder)
}
