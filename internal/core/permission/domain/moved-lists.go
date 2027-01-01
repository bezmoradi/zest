package domain

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	brokenByLines = "\n'\"\\"
	brokenByWords = brokenByLines + " \t"

	onlyActs = "-exec"
	actsEnd  = ";"
)

var (
	HoldMoveIgnored = asks.NoUndo.Reason("it moves what git ignores, which `/undo` can't put back")
)

var (
	movedWords   = map[asks.Reason]asks.Reason{HoldDeleteGit: HoldChangeGit, HoldDeleteRepository: HoldChangeGit, HoldDeleteIgnored: HoldMoveIgnored}
	movedReasons = []asks.Reason{HoldChangeGit, HoldMoveIgnored}

	onlyDropsLines = map[string]string{"sort": "bdfghnruVz", "uniq": "diuz", "grep": "EFivwxz"}
	lineCounts     = []string{"head", "tail"}
	quietPrints    = []string{"-print", "-print0"}
	moveLetters    = "fintuv"
	xargsQuiet     = []string{"--no-run-if-empty", "--verbose"}
)

type movedList struct {
	find   findCommand
	target string
	breaks string
}

func (s Spot) movedListHold(args []string, call Call) (hold Hold, judged bool) {
	list, known := s.movedList(args, call)
	if !known || s.WalkFolder == nil || s.Ignored == nil || !s.staysInside(list, call) {
		return Hold{}, false
	}
	s.countsRebuilt = true
	found := func(kinds asks.Set) Hold {
		s.Kinds, s.words = kinds, movedWords
		return s.foundDeletesHold(list.find, Call{Globs: call.Globs, Words: call.Words})
	}
	kinds := s.Kinds
	if hold = found(asks.All()); hold.Asks() && !hold.TooLong() && !slices.Contains(movedReasons, hold.reason) {
		return Hold{}, false
	}
	if hold.Asks() && !hold.When(kinds).Asks() {
		hold = found(kinds)
	}
	if hold.reason == HoldChangeGit {
		hold.subject = path.Join(hold.subject, gitFolderName)
	}
	if hold.Asks() {
		return hold, true
	}
	return Hold{}, s.namesMoveWhole(list, call)
}

func (s Spot) movedList(args []string, call Call) (movedList, bool) {
	breaks, plain := plainXargs(call.Wrapper)
	target, named := movedTo(args, call.Replaced)
	if !call.Piped || !plain || !named || len(call.Upstream) == 0 || slices.ContainsFunc(call.Upstream[1:], func(stage []string) bool { return !dropsLines(stage) }) {
		return movedList{}, false
	}
	find, plain := plainFind(call.Upstream[0])
	return movedList{find: find, target: target, breaks: breaks}, plain
}

func plainXargs(words []string) (breaks string, plain bool) {
	if len(words) == 0 || words[0] != xargsProgram {
		return "", false
	}
	breaks = brokenByWords
	whole, counts := false, false
	for i := 1; i < len(words) && strings.HasPrefix(Written(words[i]), "-"); i++ {
		switch {
		case Unread(words[i]):
			return "", false
		case words[i] == "--null":
			whole = true
			continue
		case slices.Contains(xargsQuiet, words[i]):
			continue
		}
		for letters := words[i][1:]; letters != ""; letters = letters[1:] {
			switch letters[0] {
			case '0':
				whole = true
				continue
			case 'r', 't', 'x':
				continue
			case 'I':
				breaks = brokenByLines
			case 'n', 'L', 'P':
				counts = counts || letters[0] != 'P'
			default:
				return "", false
			}
			if letters[1:] == "" {
				i++
			}
			break
		}
	}
	plain = !counts || breaks != brokenByLines
	if whole {
		breaks = ""
	}
	return breaks, plain
}

func movedTo(args, replaced []string) (target string, ok bool) {
	for i := 0; i < len(args) && strings.HasPrefix(Written(args[i]), "-"); i++ {
		letters := strings.TrimLeft(Written(args[i])[1:], moveLetters)
		if Unread(args[i]) || args[i] == loneDash || letters != "" {
			return "", false
		}
	}
	given := moveOptions.joinedArguments(args)
	target, sources := given.destination()
	switch {
	case target == "", Unread(target), strings.ContainsAny(target, GlobChars), climbs(target):
		return "", false
	case len(replaced) == 0:
		return target, given.has(optTarget) && len(sources) == 0
	}
	return target, len(replaced) == 1 && len(sources) == 1 && Written(sources[0]) == replaced[0]
}

func dropsLines(stage []string) bool {
	name, args := stage[0], stage[1:]
	if slices.ContainsFunc(args, Unread) {
		return false
	}
	if slices.Contains(lineCounts, name) {
		if wordAt(args, 0) == "-n" {
			args = []string{"-" + wordAt(args, 1)}
		}
		count, dashed := strings.CutPrefix(wordAt(args, 0), "-")
		return dashed && len(args) == 1 && strings.Trim(strings.TrimPrefix(count, "n"), "0123456789") == ""
	}
	letters, known := onlyDropsLines[name]
	if !known {
		return false
	}
	patterns := 0
	for _, arg := range args {
		if options, dashed := strings.CutPrefix(arg, "-"); dashed {
			if options == "" || strings.Trim(options, letters) != "" || patterns > 0 {
				return false
			}
			continue
		}
		patterns++
	}
	return name == "grep" && patterns == 1 || patterns == 0 && name != "grep"
}

func plainFind(words []string) (findCommand, bool) {
	if words[0] != "find" || slices.ContainsFunc(words, func(word string) bool { return Unread(word) && !oneWord(word) }) {
		return findCommand{}, false
	}
	f := readFind(words[1:])
	if f.fromFile || f.links || slices.ContainsFunc(f.starts, func(start string) bool {
		return start == "" || Unread(start) || strings.IndexByte(GlobChars+"-", start[0]) >= 0
	}) {
		return findCommand{}, false
	}
	f.runs = map[int][]removal{}
	var expr []string
	for i := 0; i < len(f.expr); {
		end := min(testEnd(f.expr, i), len(f.expr))
		switch word := f.expr[i]; {
		case Unread(word), slices.Contains(findActions, word) && !slices.Contains(quietPrints, word):
			return findCommand{}, false
		case slices.Contains(quietPrints, word):
			expr = f.printsAt(expr)
		default:
			expr = append(expr, f.expr[i:end]...)
		}
		i = end
	}
	if len(f.runs) == 0 {
		if len(expr) > 0 {
			expr = slices.Concat([]string{"("}, expr, []string{")"})
		}
		expr = f.printsAt(expr)
	}
	f.expr = expr
	return f, true
}

func (f findCommand) printsAt(expr []string) []string {
	f.runs[len(expr)] = []removal{{folders: true}}
	return append(expr, onlyActs, actsEnd)
}

func (s Spot) staysInside(list movedList, call Call) bool {
	if call.AfterCd {
		return false
	}
	places := []string{list.target}
	for _, start := range list.find.starts {
		if climbs(start) {
			return false
		}
		matched, whole := s.matches(s.absolute(start), call.Globs)
		if !whole || !s.Effort.Spend(len(matched)*pathSteps) {
			return false
		}
		places = append(places, matched...)
	}
	for _, place := range places {
		abs := s.absolute(place)
		for _, path := range s.withReal([]string{abs}) {
			root, inside := s.projectOf(path)
			if !inside {
				return false
			}
			rel, err := filepath.Rel(root, path)
			if err != nil || gitFolderIn(filepath.ToSlash(rel)) != "" {
				return false
			}
		}
	}
	into := s.absolute(list.target)
	return s.Exists != nil && s.IsFolder != nil && (!s.Exists(into) || s.IsFolder(into))
}

func (s Spot) namesMoveWhole(list movedList, call Call) bool {
	into := s.absolute(list.target)
	safe := func(name string) bool {
		if strings.ContainsAny(name, list.breaks) {
			return false
		}
		over := filepath.Join(into, path.Base(name))
		return !s.Effort.Spend(matchSteps) || !s.Exists(over) || s.IsFolder(over) || s.Ignored(over, s.Effort) == IgnoreFinding{}
	}
	for _, start := range list.find.entered() {
		if strings.ContainsAny(start, list.breaks) {
			return false
		}
		places, whole := s.matches(s.absolute(start), call.Globs)
		for _, place := range places {
			itself, each := list.find.judged(s.Effort, start, s.IsFolder(place))
			if startIsFound(list.find.expr) && itself.deletes && !safe(s.matchedName(start, s.absolute(start), place)) {
				return false
			}
			name := strings.TrimRight(s.matchedName(start, s.absolute(start), place), "/")
			whole = s.WalkFolder(s.deleted(place, start), s.Effort, func(rel string, entry fs.DirEntry, _ func() IgnoreFinding) error {
				walks, pruned := each(rel, entry)
				if slices.ContainsFunc(walks, func(w findWalk) bool { return len(w.reached) > 0 }) && !safe(name+"/"+rel) {
					whole = false
					return fs.SkipAll
				}
				if entry.IsDir() && pruned {
					return fs.SkipDir
				}
				return nil
			}) && whole
		}
		if !whole {
			return false
		}
	}
	return !s.Effort.Spent()
}
