package domain

import (
	"regexp"
	"slices"
	"strings"
)

var (
	findPrints  = []string{"-print", "-print0", "-printf"}
	findActions = slices.Concat(findPrints, findRunsCommand, []string{findDeletes, "-ls", "-fls", "-fprint", "-fprint0", "-fprintf"})
	keepsLines  = []string{"cat", "head", "sort", "tail", "tr", "uniq"}
	grepNames   = []string{"grep", "egrep", "fgrep"}

	grepOptions = options{
		short: table(map[option][]byte{
			optValue: []byte("ABCDdm"), optPattern: []byte("e"), optPatternFile: []byte("f"), optLists: []byte("lL"), optRecurses: []byte("rR"),
			optInverts: []byte("v"), optLiteral: []byte("F"), optExtended: []byte("EP"), optAnyCase: {'i', 'y'},
		}),
		long: table(map[option][]string{
			optFlag: {"color", "colour", "context", "count", "line-number", "no-messages", "null", "only-matching", "quiet", "silent", "text", "with-filename", "word-regexp", "line-regexp"},
			optValue: {
				"after-context", "before-context", "binary-files", "devices", "directories", "exclude-from", "label", "max-count",
			},
			optPattern:     {"regexp"},
			optPatternFile: {"file"},
			optLists:       {"files-with-matches", "files-without-match"},
			optRecurses:    {"recursive", "dereference-recursive"},
			optInverts:     {"invert-match"},
			optLiteral:     {"fixed-strings"},
			optExtended:    {"extended-regexp", "perl-regexp"},
			optAnyCase:     {"ignore-case"},
			optSkipsFolder: {"exclude-dir"},
			optSkipsFile:   {"exclude"},
			optOnlyFiles:   {"include"},
		}),
	}

	ripgrepOptions = options{
		exact: true,
		short: table(map[option][]byte{
			optValue: []byte("ABCEMTdjmrt"), optPattern: []byte("e"), optPatternFile: []byte("f"), optLists: []byte("l"), optGlob: []byte("g"), optHidden: []byte("."), optUnrestricted: []byte("u"),
		}),
		long: table(map[option][]string{
			optValue: {
				"after-context", "before-context", "color", "colors", "context", "context-separator", "dfa-size-limit", "encoding", "engine", "field-context-separator", "field-match-separator",
				"hostname-bin", "hyperlink-format", "iglob", "ignore-file", "max-columns", "max-count", "max-depth", "max-filesize", "path-separator", "pre", "pre-glob", "regex-size-limit",
				"replace", "sort", "sortr", "threads", "type", "type-add", "type-clear", "type-not",
			},
			optPattern:      {"regexp"},
			optPatternFile:  {"file"},
			optLists:        {"files", "files-with-matches", "files-without-match"},
			optGlob:         {"glob"},
			optHidden:       {"hidden"},
			optUnrestricted: {"unrestricted"},
		}),
	}
	ripgrepTypes = []string{"-t", "--type"}
	anyDepthEnds = []string{"/**", "/*", "/"}
)

func (s Spot) listedFiles(stages [][]string) (fileList, bool) {
	if len(stages) == 0 {
		return fileList{}, false
	}
	list, known := s.printedBy(stages[0])
	if known && list.unclear {
		return list, true
	}
	for _, stage := range stages[1:] {
		if !known {
			return fileList{}, false
		}
		list.keeps, known = s.narrowed(list.keeps, stage)
	}
	list.unclear = list.absolute && list.keeps != nil
	return list, known
}

func (s Spot) lastRun(words []string) (name string, args []string) {
	commands := Reach(s.Effort, Call{Words: words}).Commands
	if len(commands) == 0 {
		return "", nil
	}
	if ProgramKey(words[0]) == "find" {
		return "find", words[1:]
	}
	last := commands[len(commands)-1].Words
	return ProgramKey(last[0]), last[1:]
}

func (s Spot) printedBy(words []string) (fileList, bool) {
	if call, runs := fdIn(s.Effort, words); runs {
		return s.fdFiles(call), true
	}
	name, args := s.lastRun(words)
	switch {
	case name == "find":
		return s.foundFiles(args)
	case slices.Contains(grepNames, name):
		return grepFiles(args)
	case name == "rg":
		return ripgrepFiles(args)
	}
	return fileList{}, false
}

func (s Spot) foundFiles(args []string) (fileList, bool) {
	f := readFind(args)
	if f.fromFile {
		return fileList{}, false
	}
	f.runs = map[int][]removal{}
	expr := slices.Clone(f.expr)
	acts, prints := false, false
	for i := 0; i < len(f.expr); i = testEnd(f.expr, i) {
		word := f.expr[i]
		acts = acts || slices.Contains(findActions, word)
		switch {
		case slices.Contains(findRunsCommand, word) && s.listsMatches(f.expr[i+1:execEnd(f.expr, i+1)]):
			prints = true
			f.runs[i] = []removal{{}}
		case slices.Contains(findPrints, word):
			prints = true
			expr[i] = findDeletes
			if word == "-printf" && i+1 < len(expr) {
				expr[i+1] = "-true"
			}
		}
	}
	if !acts {
		prints = true
		f.runs = nil
		if len(expr) > 0 {
			expr = slices.Concat([]string{"("}, expr, []string{")"})
		}
		expr = append(expr, findDeletes)
	}
	f.expr = expr
	return fileList{find: f}, prints
}

func (s Spot) listsMatches(words []string) bool {
	if len(words) == 0 {
		return false
	}
	name, args := s.lastRun(words)
	return slices.Contains(grepNames, name) && grepOptions.joinedArguments(args).has(optLists)
}

func grepFiles(args []string) (fileList, bool) {
	given := grepOptions.joinedArguments(args)
	if !given.has(optLists) {
		return fileList{}, false
	}
	starts := given.operands
	if !given.has(optPattern) && !given.has(optPatternFile) {
		starts = starts[min(1, len(starts)):]
	}
	bare := len(starts) == 0
	var expr []string
	switch {
	case !given.has(optRecurses) && bare:
		return fileList{}, false
	case !given.has(optRecurses):
		expr = append(expr, findDepth, "0")
	case bare:
		starts = []string{"."}
	}
	for _, name := range named(given.values(optSkipsFolder)) {
		expr = append(expr, "-type", "d", "-name", strings.TrimSuffix(name, "/"), "-prune", "-o")
	}
	expr = append(expr, "-type", "f")
	for _, name := range named(given.values(optSkipsFile)) {
		expr = append(expr, "!", "-name", name)
	}
	if only := named(given.values(optOnlyFiles)); len(only) > 0 {
		expr = append(expr, anyNamed("-name", only)...)
	}
	return fileList{find: findCommand{starts: starts, expr: append(expr, findDeletes)}, bare: bare}, true
}

func ripgrepFiles(args []string) (fileList, bool) {
	given := ripgrepOptions.joinedArguments(args)
	hidden := given.has(optHidden) || len(given.values(optUnrestricted)) > 1
	typed := slices.ContainsFunc(args, func(arg string) bool {
		return slices.ContainsFunc(ripgrepTypes, func(option string) bool { return strings.HasPrefix(arg, option) && !strings.HasPrefix(arg, "--type-") })
	})
	if typed || !given.has(optLists) {
		return fileList{}, false
	}
	starts := given.operands
	if !given.has(optPattern) && !given.has(optPatternFile) && !slices.Contains(args, "--files") {
		starts = starts[min(1, len(starts)):]
	}
	bare := len(starts) == 0
	if bare {
		starts = []string{"."}
	}
	if !hidden {
		starts = slices.DeleteFunc(slices.Clone(starts), func(start string) bool { return gitFolderIn(inputQuotes.Replace(Written(start))) == "" })
		if len(starts) == 0 {
			return fileList{}, false
		}
	}
	var skipped, only []string
	for _, glob := range named(given.values(optGlob)) {
		glob, skips := strings.CutPrefix(glob, "!")
		name := strings.TrimPrefix(strings.TrimPrefix(glob, anyFolderAbove), "/")
		if skips {
			for _, end := range anyDepthEnds {
				name = strings.TrimSuffix(name, end)
			}
			skipped = append(skipped, name)
			continue
		}
		only = append(only, name)
	}
	var expr []string
	for _, name := range skipped {
		expr = append(expr, "-name", name, "-prune", "-o")
	}
	expr = append(expr, "-type", "f")
	if len(only) > 0 && !slices.ContainsFunc(only, func(name string) bool { return strings.Contains(name, "/") }) {
		expr = append(expr, anyNamed("-name", only)...)
	}
	return fileList{find: findCommand{starts: starts, expr: append(expr, findDeletes)}, bare: bare}, true
}

func anyNamed(test string, names []string) []string {
	out := []string{"("}
	for i, name := range names {
		if i > 0 {
			out = append(out, "-o")
		}
		out = append(out, test, name)
	}
	return append(out, ")")
}

func named(patterns []string) []string {
	var out []string
	for _, pattern := range patterns {
		out = append(out, braceChoices(pattern)...)
	}
	return out
}

func braceChoices(word string) []string {
	bare := inputQuotes.Replace(Written(word))
	before, rest, opens := strings.Cut(bare, "{")
	inside, after, closes := strings.Cut(rest, "}")
	if !Unread(word) || !opens || !closes || !strings.Contains(inside, ",") || strings.ContainsAny(before+inside+after, "{}$`") {
		return []string{word}
	}
	var out []string
	for choice := range strings.SplitSeq(inside, ",") {
		out = append(out, before+choice+after)
	}
	return out
}

func (s Spot) narrowed(keeps func(string) bool, stage []string) (func(string) bool, bool) {
	name, args := s.lastRun(stage)
	switch {
	case slices.Contains(keepsLines, name):
		return keeps, true
	case !slices.Contains(grepNames, name):
		return nil, false
	}
	given := grepOptions.joinedArguments(args)
	if ProgramKey(stage[0]) == xargsProgram {
		return keeps, given.has(optLists)
	}
	matches, readable := grepMatcher(name, given)
	if !readable {
		return keeps, true
	}
	inverts := given.has(optInverts)
	return func(path string) bool { return (keeps == nil || keeps(path)) && matches(path) != inverts }, true
}

func grepMatcher(name string, given arguments) (matches func(string) bool, readable bool) {
	patterns := given.values(optPattern)
	if len(patterns) == 0 && len(given.operands) > 0 {
		patterns = given.operands[:1]
	}
	if len(patterns) == 0 || given.has(optPatternFile) || slices.ContainsFunc(patterns, Unread) {
		return nil, false
	}
	var all []*regexp.Regexp
	for _, pattern := range patterns {
		switch {
		case name == "fgrep" || given.has(optLiteral):
			pattern = regexp.QuoteMeta(pattern)
		case name != "egrep" && !given.has(optExtended):
			pattern = extendedPattern(pattern)
		}
		if given.has(optAnyCase) {
			pattern = "(?i)" + pattern
		}
		read, err := regexp.Compile(pattern)
		if err != nil {
			return nil, false
		}
		all = append(all, read)
	}
	return func(path string) bool {
		return slices.ContainsFunc(all, func(r *regexp.Regexp) bool { return r.MatchString(path) })
	}, true
}

func extendedPattern(basic string) string {
	const swapped = "|(){}+?"
	var b strings.Builder
	for i := 0; i < len(basic); i++ {
		switch {
		case strings.IndexByte(swapped, basic[i]) >= 0:
			b.WriteByte('\\')
		case basic[i] == '\\' && i+1 < len(basic):
			i++
			if strings.IndexByte(swapped, basic[i]) < 0 {
				b.WriteByte('\\')
			}
		}
		b.WriteByte(basic[i])
	}
	return b.String()
}
