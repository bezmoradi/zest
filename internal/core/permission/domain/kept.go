package domain

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	opensNothing = []string{
		"echo", "printf", "pwd", "basename", "dirname", "which", "type", "true", "false", ":", "exit",
		"read", "export", "local", "declare", "readonly", "unset", "set", "shift", "return", "break", "continue",
	}
	onlyReaders = slices.Concat(opensNothing, []string{
		"cat", "head", "tail", "ls", "stat", "wc", "du", "df", "diff", "cmp", "grep", "egrep", "fgrep", "rg", "jq",
		"cut", "tr", "nl", "od", "hexdump", "strings", "tac", "column", "comm",
		"md5", "md5sum", "sha1sum", "sha256sum", "shasum", "cksum",
		"realpath", "readlink", "test", "[", "[[", "cd", "pushd", "popd",
	})
	systemFolders   = []string{"/bin", "/usr/bin"}
	gitReaders      = []string{"blame", "cat-file", "diff", "grep", "log", "ls-files", "ls-tree", "merge-base", "rev-list", "rev-parse", "show", "status"}
	gitReadsAsIs    = []string{"--no-pager", "-P", "--no-optional-locks", "--no-replace-objects", "--literal-pathspecs", "-C"}
	findChanges     = []string{"-delete", "-fprint", "-fprint0", "-fprintf", "-fls"}
	readerRuns      = []string{"--pre", "--hostname-bin", "--output", "--open-files-in-pager"}
	loaderVariables = []string{"LD_", "DYLD_"}
	readerVariables = map[string][]string{"git": {"GIT_", homeVariable, configHomeVariable, "PAGER"}, "rg": {"RIPGREP_CONFIG_PATH"}}
	commandChangers = []string{"alias", "hash", "enable"}
	folderListers   = []string{"find", "fd", "fdfind", "grep", "egrep", "fgrep", "rg", "ls", "du", "tree"}
	contentReaders  = []string{"grep", "egrep", "fgrep", "rg", "diff"}
	gitHistories    = []string{"log", "rev-list", "show"}
	gitSearches     = []string{"-S", "-G", "--grep", "--author", "--committer"}
	folderOptions   = []string{"-C", "-d", "-t", "--chdir", "--cwd", "--destination", "--directory", "--git-dir", "--output-directory", "--prefix", "--root", "--target-directory", "--work-tree"}
	otherTreeSearch = []string{"--no-index", "--untracked"}
	rootAsValue     = map[string][]string{"docker": {"-w", "--workdir"}, "podman": {"-w", "--workdir"}, "go": {"-run", "-bench", "-skip"}, "kubectl": {"--raw"}, "npx": {"--base"}, "vite": {"--base"}}
	textPrograms    = []string{"awk", "gawk", "mawk", "nawk", "sed", "sort", "uniq", "join", "paste"}
	pathJoinable    = "._-"
	textBreaks      = " \t\n;|&<>()'\"`=,:"
	zestHomeRead    = regexp.MustCompile(`\$\{?` + zestHomeVariable + `\b`)
)

func (c Call) onlyReads(step Step, effort *Effort) bool {
	name, args := foldedProgram(c.Words)
	if folder, _ := filepath.Split(Written(c.Words[0])); folder != "" && !slices.Contains(systemFolders, filepath.Clean(folder)) {
		return false
	}
	if c.Values.ChangesAny(func(variable string) bool { return steers(name, variable) }) || slices.ContainsFunc(step.Commands, movesPath) {
		return false
	}
	switch name {
	case "find":
		return c.findOnlyReads(args, step, effort)
	case "git":
		own, at := gitOwnOptions(c.Words[1:])
		if len(args) == 0 || !slices.Contains(gitReaders, args[0]) || at == len(c.Words)-1 ||
			slices.ContainsFunc(own, func(o gitOption) bool { return !slices.Contains(gitReadsAsIs, o.name) }) {
			return false
		}
	default:
		if !slices.Contains(onlyReaders, name) || slices.Contains(folderChangers, name) && slices.ContainsFunc(args, Unread) {
			return false
		}
	}
	takesReaderRuns := name == "git" || name == "rg"
	return !slices.ContainsFunc(args, func(arg string) bool {
		return takesReaderRuns && (mayBeOption(arg) || bracesHoldOption(arg)) || slices.ContainsFunc(readerRuns, func(option string) bool { return shortened(arg, option) }) || name == "git" && shortFlag(arg, 'O', "")
	})
}

func movesPath(call Call) bool {
	return ProgramKey(call.Words[0]) == "env" && slices.ContainsFunc(call.Words[1:], func(word string) bool { return shortFlag(word, 'P', "uSC") })
}

func mayBeOption(word string) bool {
	written := inputQuotes.Replace(Written(word))
	return Unread(word) && written != "" && strings.ContainsAny(written[:1], expansionChars)
}

func (c Call) findOnlyReads(args []string, step Step, effort *Effort) bool {
	if !effort.Spend(len(args)) || slices.ContainsFunc(args, func(arg string) bool { return Unread(arg) || slices.Contains(findChanges, arg) }) {
		return false
	}
	for i := 0; i < len(args); i++ {
		if !slices.Contains(findRunsCommand, args[i]) {
			continue
		}
		from := i + 1
		i = execEnd(args, from)
		if c.Words = args[from:i]; len(c.Words) == 0 || !c.onlyReads(step, effort) {
			return false
		}
	}
	return true
}

func steers(program, variable string) bool {
	return variable == "PATH" || variable == "path" || slices.ContainsFunc(slices.Concat(loaderVariables, readerVariables[program]), func(start string) bool { return strings.HasPrefix(variable, start) })
}

func (s Spot) guarding(places ...[]string) Spot {
	s.kept = slices.Concat(places...)
	return s
}

func (s Spot) keptHold(call Call, step Step) (changes, reads string) {
	hold := func(why string) string { return about(why, call.shown(call.Words)) }
	if s.guarding(s.Places.Own, s.Places.Agents).startsWithin(call) {
		return hold(refusedKept), ""
	}
	if !s.renamed && call.onlyReads(step, s.Effort) {
		s.reading, s.named = true, s.namedOwn
		if s.guarding(s.Places.Own).takesKept(call, step) {
			return "", hold(refusedOwn)
		}
		return "", ""
	}
	all := s.guarding(s.Places.Own, s.Places.Program, s.Places.Agents)
	if all.takesKept(call, step) || all.spellsKept(call.Stdin.Text) || all.namesKept(call.Values.Assigned(), call) {
		return hold(refusedKept), ""
	}
	return "", ""
}

func (s Spot) startsWithin(call Call) bool {
	program := call.Words[0]
	return strings.Contains(program, "/") && !s.leadsToZest(call) && slices.ContainsFunc(s.braced(program), func(path string) bool { return s.reachesKept(path, call.Place, call.Globs) })
}

func (s Spot) takesKept(call Call, step Step) bool {
	opened := openedOf(append([]string{call.Words[0]}, call.ownWords(step)...))
	if s.named && (call.Args.Kind != InputNone || slices.ContainsFunc(opened, Unread)) {
		return true
	}
	return s.namesKept(opened, call) || s.standsInKept(call) ||
		call.Args.Kind != InputNone && slices.ContainsFunc(call.Upstream, func(stage []string) bool { return s.namesKept(openedOf(stage), call) })
}

func (s Spot) namesKeptIn(read Survey) bool {
	for survey := range read.all() {
		if slices.ContainsFunc(survey.Sources, func(text string) bool {
			return s.spellsKept(text) || slices.ContainsFunc(pathsInText(text), func(path string) bool { return s.reachesKept(path, Place{}, GlobSettings{}) })
		}) {
			return true
		}
	}
	return read.Any(func(step Step) bool {
		return slices.ContainsFunc(step.Commands, func(call Call) bool {
			listsBelow, holds := slices.Contains(folderListers, ProgramKey(call.Words[0])), s.holding(call)
			return call.Captured && slices.ContainsFunc(s.bracedAll(printedOf(call.Words)), func(word string) bool {
				return s.spellsKept(word) || s.reachesKept(word, call.Place, call.Globs) || listsBelow && holds(word, call.Place)
			})
		})
	})
}

func printedOf(words []string) []string {
	if slices.ContainsFunc(words[1:], func(arg string) bool { return shortFlag(arg, 'o', "") || arg == "--only-matching" }) {
		return words[1:]
	}
	return withoutPatterns(words)
}

func openedOf(words []string) []string {
	if slices.Contains(opensNothing, ProgramKey(words[0])) {
		return nil
	}
	options, last := rootAsValue[ProgramKey(words[0])], ""
	return withoutPatterns(slices.DeleteFunc(slices.Clone(words), func(word string) bool {
		drop := word == "/" && slices.Contains(options, last)
		last = word
		return drop
	}))
}

type search struct {
	arguments

	patterns []string
	fromHere bool
}

func searchOf(words []string) search {
	name, args := foldedProgram(words)
	var out search
	switch {
	case slices.Contains(grepNames, name):
		out.arguments = grepOptions.joinedArguments(args)
		out.fromHere = out.has(optRecurses)
	case name == "rg":
		out.arguments, out.fromHere = ripgrepOptions.joinedArguments(args), true
	case name == "git" && wordAt(args, 0) == "grep":
		out.arguments, out.fromHere = grepOptions.joinedArguments(args[1:]), true
	case name == "find":
		out.fromHere = len(args) == 0 || strings.HasPrefix(args[0], "-")
	}
	if out.has(optPattern) {
		out.patterns = out.values(optPattern)
	}
	if len(out.patterns) == 0 && !out.has(optPatternFile) && !slices.Contains(args, "--files") && len(out.operands) > 0 {
		out.patterns, out.operands = out.operands[:1], out.operands[1:]
	}
	out.fromHere = out.fromHere && len(out.operands) == 0
	return out
}

func withoutPatterns(words []string) []string {
	if name, args := foldedProgram(words); name == "git" && slices.Contains(gitHistories, wordAt(args, 0)) {
		return withoutValues(words[1:], gitSearches)
	}
	out := slices.Clone(words[1:])
	for _, pattern := range searchOf(words).patterns {
		text := Written(pattern)
		if at := slices.IndexFunc(out, func(word string) bool {
			return text != "" && (Written(word) == text || opening(word) != "" && opening(word)[0] == '-' && strings.HasSuffix(word, text))
		}); at >= 0 {
			out = slices.Delete(out, at, at+1)
		}
	}
	return out
}

func withoutValues(words, options []string) []string {
	var out []string
	for i := 0; i < len(words); i++ {
		word := opening(words[i])
		if slices.Contains(options, word) {
			i++
			continue
		}
		if !slices.ContainsFunc(options, func(option string) bool { return strings.HasPrefix(word, option) }) {
			out = append(out, words[i])
		}
	}
	return out
}

func (c Call) searches() bool {
	name, args := foldedProgram(c.Words)
	switch name {
	case "find":
		return slices.ContainsFunc(args, func(arg string) bool { return slices.Contains(findRunsCommand, arg) })
	case "git":
		return wordAt(args, 0) == "diff" || slices.ContainsFunc(args, func(arg string) bool {
			return slices.ContainsFunc(otherTreeSearch, func(option string) bool { return shortened(arg, option) })
		})
	}
	return slices.Contains(contentReaders, name)
}

func (c Call) ownWords(step Step) []string {
	words := c.Words
	for _, inner := range step.Commands {
		if n := len(words) - len(inner.Words); n > 0 && slices.Equal(words[n:], inner.Words) {
			words = words[:n]
		}
	}
	return slices.DeleteFunc(slices.Clone(words[1:]), func(word string) bool {
		return slices.ContainsFunc(step.Scripts, func(script Script) bool { return strings.Contains(script.Written, Written(word)) })
	})
}

func (s Spot) standsInKept(call Call) bool {
	if slices.Contains(opensNothing, ProgramKey(call.Words[0])) {
		return false
	}
	holds := s.holding(call)
	if s.reading && call.searches() && !call.Piped && call.Stdin.Kind == InputNone && searchOf(call.Words).fromHere && holds(currentFolder, call.Place) {
		return true
	}
	if !call.AfterCd {
		return s.reachesKept(currentFolder, call.Place, call.Globs)
	}
	return slices.ContainsFunc(call.Folders, func(folder string) bool {
		return s.reachesKept(folder, Place{}, call.Globs) || !s.reading && holds(folder, Place{})
	})
}

func (s Spot) namesKept(words []string, call Call) bool {
	reaches := func(path string) bool { return s.reachesKept(path, call.Place, call.Globs) }
	holds, looksBelow := s.holding(call), !s.reading || call.searches()
	return slices.ContainsFunc(s.bracedAll(words), func(word string) bool {
		return s.spellsKept(word) || slices.ContainsFunc(pathsWithin(word), func(path string) bool {
			return reaches(path) || looksBelow && holds(path, call.Place)
		}) || slices.ContainsFunc(pathsInText(word), reaches)
	})
}

func pathsInText(word string) []string {
	written := Written(word)
	if !strings.ContainsAny(written, textBreaks) {
		return nil
	}
	fields := strings.FieldsFunc(written, func(r rune) bool { return strings.ContainsRune(textBreaks, r) })
	slices.Sort(fields)
	return slices.DeleteFunc(slices.Compact(fields), func(field string) bool {
		return field[0] != '.' && !strings.Contains(field, "/") || strings.ContainsAny(field, expansionChars+GlobChars)
	})
}

func pathsWithin(word string) []string {
	written, out := Written(word), []string{word}
	add := func(option, value string) {
		if value == "/" && !slices.Contains(folderOptions, option) {
			return
		}
		if Unread(word) {
			value = UnreadWord(value)
		}
		out = append(out, value)
	}
	if name, value, given := strings.Cut(written, "="); given {
		add(name, value)
	}
	if len(written) > len("-C") && written[0] == '-' && written[1] != '-' {
		add(written[:len("-C")], written[len("-C"):])
	}
	for _, path := range out {
		if source, _, bound := strings.Cut(path, ":"); bound && source != "" {
			out = append(out, source)
		}
	}
	return out
}

func (s Spot) spellsKept(word string) bool {
	if s.leadsToZestHome(word) {
		return true
	}
	written := inputQuotes.Replace(Written(word))
	text := FoldName(written)
	namesHome := strings.Contains(written, homeVariable) || strings.Contains(written, "~")
	expands := namesHome || strings.ContainsAny(written, "$`")
	for _, kept := range s.kept {
		spelled := []string{kept}
		if rest, inHome := strings.CutPrefix(kept, s.Places.Home+string(filepath.Separator)); inHome && s.Places.Home != "" {
			for _, home := range homeSpellings {
				spelled = append(spelled, home+"/"+rest)
			}
			if namesHome || expands && slices.Contains(s.Places.Own, kept) {
				spelled = append(spelled, "/"+rest)
			}
		}
		if slices.ContainsFunc(spelled, func(path string) bool { return holdsPath(text, FoldName(path)) }) {
			return true
		}
	}
	return false
}

func (s Spot) leadsToZestHome(word string) bool {
	return s.filledIn && zestHomeRead.MatchString(Written(word))
}

func holdsPath(text, path string) bool {
	for {
		_, after, found := strings.Cut(text, path)
		if !found {
			return false
		}
		if after == "" || !plainLetter(after[0]) {
			return true
		}
		text = after
	}
}

func plainLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte(pathJoinable, c) >= 0
}

func (s Spot) reachesKept(word string, place Place, globs GlobSettings) bool {
	if Unread(word) {
		path, ok := InHome(word, s.Places.Home)
		if !ok {
			return s.leadsToZestHome(word) || s.startsKept(word, place)
		}
		word = path
	}
	if place.Unseen && !filepath.IsAbs(word) && s.endsKept(word, globs) {
		return true
	}
	if !s.Effort.Spend(place.steps(word)) {
		return false
	}
	kept := Places{Own: s.keptSpelled()}
	for _, path := range s.paths(place, word) {
		matched, _ := s.matches(path, globs)
		if slices.ContainsFunc(s.withReal(slices.Clone(matched)), kept.OwnFolder) {
			return true
		}
	}
	return false
}

func (s Spot) endsKept(word string, globs GlobSettings) bool {
	path := filepath.Clean(word)
	for strings.HasPrefix(path, "../") {
		path = path[len("../"):]
	}
	hidden := globs.Hidden || strings.HasPrefix(path, ".")
	path = "/" + path
	return slices.ContainsFunc(s.Places.Own, func(kept string) bool {
		rest, inHome := strings.CutPrefix(kept, s.Places.Home+string(filepath.Separator))
		return slices.ContainsFunc([]string{filepath.Base(kept), rest}, func(name string) bool {
			return strings.HasPrefix(name, ".") && (name != rest || inHome) && (within(path, "/"+name) || hidden && globReaches(path, "/"+name))
		})
	})
}

func (s Spot) startsKept(word string, place Place) bool {
	folder, name := filepath.Split(readableStart(word, s.Places.Home))
	if folder == "" && name == "" {
		return false
	}
	kept := Places{Own: s.keptSpelled()}
	return slices.ContainsFunc(s.withReal(s.paths(place, folder)), func(at string) bool {
		return kept.OwnFolder(at) || name != "" && slices.ContainsFunc(kept.Own, func(path string) bool {
			return strings.HasPrefix(FoldName(path), FoldName(filepath.Join(at, name)))
		})
	})
}

func (s Spot) holding(call Call) func(word string, place Place) bool {
	program := ProgramKey(call.Words[0])
	if slices.Contains(textPrograms, program) {
		return func(string, Place) bool { return false }
	}
	var above map[string]bool
	return func(word string, place Place) bool {
		if Unread(word) {
			path, ok := InHome(word, s.Places.Home)
			if !ok {
				return false
			}
			word = path
		}
		if above == nil {
			above = s.foldersOfKept(s.reading || program == "find" || slices.Contains(deleters, program))
		}
		return s.Effort.Spend(place.steps(word)) && slices.ContainsFunc(s.withReal(s.paths(place, word)), func(path string) bool {
			return above[FoldName(filepath.Clean(path))]
		})
	}
}

func (s Spot) foldersOfKept(alsoInProject bool) map[string]bool {
	roots := s.spellings(s.Root)
	out := map[string]bool{}
	for _, path := range s.keptSpelled() {
		for folder := filepath.Dir(path); ; folder = filepath.Dir(folder) {
			if alsoInProject || !slices.ContainsFunc(roots, func(root string) bool { return within(folder, root) }) {
				out[FoldName(folder)] = true
			}
			if folder == filepath.Dir(folder) {
				break
			}
		}
	}
	return out
}

func (s Spot) keptSpelled() []string {
	var out []string
	for _, path := range s.kept {
		out = append(out, s.spellings(path)...)
	}
	return out
}
