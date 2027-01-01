package domain

import (
	"maps"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	fdRunEnds  = ";"
	hiddenName = ".?*"
	nameTest   = "-iname"
	nameMarks  = "-_"
)

var (
	HoldFoundDelete = asks.DeleteOutside.Reason("it deletes files that fd finds, and Zest can't tell which")
	HoldFoundChange = asks.GitHooks.Reason("it changes files that fd finds, and Zest can't tell which")
)

var (
	fdPrograms = []string{"fd", "fdfind"}

	fdPlaceholders = []string{foundPath, "{/}", "{//}", "{.}", "{/.}"}
	fdSameFolder   = []string{"{//}", "{.}"}
	fdBraces       = strings.NewReplacer("{{", "", "}}", "")
	fdKinds        = map[string]string{"f": "f", "file": "f", "d": "d", "dir": "d", "directory": "d", "l": "l", "symlink": "l"}

	fdOptions = options{
		exact: true,
		short: table(map[option][]byte{
			optFlag: []byte("01FIVghiqs"), optValue: []byte("Scdjo"), optHidden: []byte("Hu"), optLinks: []byte("L"),
			optWholePaths: []byte("p"), optSkipsFile: []byte("E"), optOnlyFiles: []byte("e"), optKinds: []byte("t"), optRuns: []byte("Xx"), optAbsolute: []byte("a"), optDetails: []byte("l"),
		}),
		long: table(map[option][]string{
			optFlag: {
				"case-sensitive", "fixed-strings", "glob", "has-results", "help", "hyperlink", "ignore", "ignore-case", "ignore-vcs",
				"no-follow", "no-hidden", "no-ignore", "no-ignore-parent", "no-ignore-vcs", "no-require-git", "one-file-system", "print0", "prune", "quiet", "regex",
				"relative-path", "require-git", "show-errors", "strip-cwd-prefix", "version",
			},
			optValue: {
				"and", "batch-size", "change-newer-than", "change-older-than", "changed-after", "changed-before", "changed-within", "color", "exact-depth",
				"ignore-file", "max-depth", "max-results", "min-depth", "newer", "older", "owner", "size", "threads",
			},
			optWholePaths: {"full-path"},
			optHidden:     {"hidden", "unrestricted"},
			optLinks:      {"follow"},
			optSkipsFile:  {"exclude"},
			optOnlyFiles:  {"extension"},
			optKinds:      {"type"},
			optRuns:       {"exec", "exec-batch"},
			optFolder:     {"base-directory"},
			optTarget:     {"search-path"},
			optAbsolute:   {"absolute-path"},
			optDetails:    {"list-details"},
			optSpells:     {"format", "path-separator"},
		}),
	}
)

type fdRun struct {
	at    int
	words []string
}

type fdCommand struct {
	find    findCommand
	folders []string
	runs    []fdRun
	unclear bool
	list    fileList
}

func readFd(call Call) fdCommand {
	var f fdCommand
	var all arguments
	words := call.Words
	for i := 1; i < len(words); {
		word := words[i]
		if word == "--" {
			all.operands = append(all.operands, words[i+1:]...)
			break
		}
		found, width := []given{}, 1
		if name, value, joined := fdOptions.joined(word); joined {
			found, _ = fdOptions.read([]string{name, value}, 0)
		} else if len(word) < 2 || word[0] != '-' {
			_, pattern := call.Patterns[word]
			if glob, unquoted := unquotedGlob(word); unquoted {
				word, pattern = glob, true
			}
			f.unclear = f.unclear || pattern && len(all.operands) == 0 || Unread(word) && (!oneWord(word) || strings.HasPrefix(opening(word), loneDash))
			all.operands = append(all.operands, word)
		} else {
			found, width = fdOptions.read(words, i)
		}
		for _, option := range found {
			f.unclear = f.unclear || option.kind == optUnknown
			if option.kind != optRuns {
				continue
			}
			run := fdRun{at: i, words: []string{option.value}}
			if width > 1 {
				run.at++
				end := run.at
				for end < len(words) && words[end] != fdRunEnds {
					end++
				}
				run.words, width = words[min(run.at, len(words)):end], end+1-i
			}
			if len(run.words) > 0 {
				run.words = withFound(run.words)
				f.runs = append(f.runs, run)
			}
		}
		all.options = append(all.options, found...)
		i += width
	}
	f.finds(all)
	return f
}

func withFound(words []string) []string {
	holds := func(word string) bool {
		word = fdBraces.Replace(word)
		return slices.ContainsFunc(fdPlaceholders, func(p string) bool { return strings.Contains(word, p) })
	}
	if slices.ContainsFunc(words, holds) {
		return words
	}
	return append(slices.Clone(words), foundPath)
}

func (f *fdCommand) finds(given arguments) {
	f.folders = given.values(optFolder)
	starts := append(given.values(optTarget), given.operands[min(1, len(given.operands)):]...)
	f.unclear = f.unclear || slices.ContainsFunc(slices.Concat(f.folders, starts), Unread)
	if len(starts) == 0 {
		starts = []string{currentFolder}
	}
	expr := []string{"-mindepth", "1"}
	if !given.has(optHidden) {
		expr = append(expr, "-name", hiddenName, "-prune", "-o")
	}
	for _, skipped := range given.values(optSkipsFile) {
		if plainName(strings.ReplaceAll(skipped, "*", "")) {
			expr = append(expr, "-name", skipped, "-prune", "-o")
		}
	}
	if kinds := given.values(optKinds); len(kinds) > 0 && !slices.ContainsFunc(kinds, func(kind string) bool { return fdKinds[kind] == "" }) {
		var letters []string
		for _, kind := range kinds {
			letters = append(letters, fdKinds[kind])
		}
		expr = append(expr, "-type", strings.Join(letters, ","))
	}
	if endings := given.values(optOnlyFiles); len(endings) > 0 && !slices.ContainsFunc(endings, func(ending string) bool { return !plainName(ending) }) {
		var names []string
		for _, ending := range endings {
			names = append(names, "*."+strings.TrimLeft(ending, "."))
		}
		expr = append(expr, anyNamed(nameTest, names)...)
	}
	if name, readable := fdNamePattern(wordAt(given.operands, 0)); readable && !given.has(optWholePaths) {
		expr = append(expr, nameTest, name)
	}
	f.list = fileList{find: findCommand{starts: starts, expr: append(slices.Clone(expr), findDeletes), follows: true, links: given.has(optLinks)}, either: true, absolute: given.has(optAbsolute)}
	f.list.unclear = f.unclear || len(f.folders) > 0 || given.has(optDetails) || given.has(optSpells)
	for _, run := range f.runs {
		expr = append(append(append(expr, findRunsCommand[0]), run.words...), fdRunEnds)
	}
	f.find = findCommand{starts: starts, expr: expr, follows: true, links: given.has(optLinks), context: Context{}.foundByFd()}
}

func plainName(name string) bool {
	return name != "" && !strings.ContainsFunc(name, func(r rune) bool { return r != '.' && !plainEnding(string(r)) && !strings.ContainsRune(nameMarks, r) })
}

func fdNamePattern(pattern string) (glob string, readable bool) {
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(pattern, "^"), "$"), `\.`)
	if rest, wild := strings.CutPrefix(parts[0], "*."); wild {
		parts = append([]string{"", rest}, parts[1:]...)
	}
	name := strings.Join(parts, ".")
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(part, ".", "?")
	}
	return "*" + strings.Join(parts, ".") + "*", plainName(name)
}

func (c Context) foundByFd() Context {
	c.Found = true
	for _, text := range fdPlaceholders[1:] {
		c = Call{Context: c}.replaces(text).Context
	}
	for _, text := range fdSameFolder {
		c.Listed = append(slices.Clone(c.Listed), Listed{Name: text, Text: true})
	}
	return c
}

func (u *unwrapper) fd(call Call, start int) {
	if !u.pays(call.Words) {
		return
	}
	f := readFd(call)
	for _, folder := range f.folders {
		call.Place = call.entersAsWritten(folder)
	}
	call.Context, call.Settled = call.foundByFd(), nil
	for _, run := range f.runs {
		call.Words = run.words
		u.command(call, start+run.at)
	}
}

func (s Spot) fdFiles(call Call) fileList {
	f := readFd(call)
	f.list.unclear = f.list.unclear || call.Args.Kind != InputNone || slices.ContainsFunc(f.runs, func(run fdRun) bool { return !s.listsMatches(run.words) })
	return f.list
}

func fdIn(effort *Effort, words []string) (Call, bool) {
	commands := Reach(effort, Call{Words: words}).Commands
	at := slices.IndexFunc(commands, func(command Call) bool { return slices.Contains(fdPrograms, ProgramKey(command.Words[0])) })
	if at < 0 || ProgramKey(words[0]) == "find" {
		return Call{}, false
	}
	return commands[at], true
}

func RunsFd(effort *Effort, words []string) bool {
	_, runs := fdIn(effort, words)
	return runs
}

func unquotedGlob(word string) (glob string, unquoted bool) {
	glob = Written(word)
	return glob, Unread(word) && strings.ContainsAny(glob, GlobChars) && !strings.ContainsAny(glob, expansionChars)
}

func (s Spot) fdHold(call Call) Hold {
	if !s.Effort.Spend(len(call.Words)) {
		return s.ExhaustedHold()
	}
	f := readFd(call)
	for _, folder := range f.folders {
		call.Place = call.entersAsWritten(folder)
	}
	if !f.unclear {
		return s.findHold(f.find, call)
	}
	started := s.startedBy(f.find)
	deletes := slices.ContainsFunc(slices.Collect(maps.Values(s.removalsRun(started))), func(runs []removal) bool { return len(runs) > 0 })
	changes := len(s.changesRun(started)) > 0
	if deletes {
		if hold := s.hold(HoldFoundDelete, call.shown(call.Words)); hold.Asks() {
			return hold
		}
	}
	if changes {
		if hold := s.hold(HoldFoundChange, call.shown(call.Words)); hold.Asks() {
			return hold
		}
	}
	if !deletes && !changes {
		return Hold{}
	}
	return s.findHold(f.find, call)
}
