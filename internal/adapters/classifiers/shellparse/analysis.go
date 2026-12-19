package shellparse

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const maxCallForms = 64

var (
	argumentRunners = []string{
		"bash", "sh", "zsh", "dash", "ksh", "mksh", "fish", "busybox", "eval", "source", ".", "exec", "builtin", "trap",
		"xargs", "watch", "parallel", "su", "runuser", "script", "ssh", "setsid", "stdbuf", "unbuffer", "flock", "chroot",
		"nsenter", "strace", "ltrace", "caffeinate", "taskset", "ionice", "chrt", "awk", "gawk", "mawk", "nawk",
	}
	inlineCodeRunners = map[string][]string{
		"python": {"-c"}, "python3": {"-c"}, "node": {"-e", "--eval", "-p", "--print"}, "perl": {"-e", "-E"},
		"ruby": {"-e"}, "php": {"-r"}, "lua": {"-e"}, "deno": {"eval"}, "bun": {"-e", "--eval"},
	}
	fileWriters = []string{
		"tee", "cp", "mv", "install", "ln", "dd", "truncate", "rsync", "perl", "chmod", "chown", "chgrp", "patch",
		"curl", "wget", "tar", "unzip",
	}
	destWriters  = []string{"cp", "mv", "install", "ln", "rsync"}
	modeWriters  = []string{"chmod", "chown", "chgrp"}
	knownReaders = []string{
		"cat", "less", "more", "head", "tail", "wc", "grep", "egrep", "fgrep", "rg", "ag", "ls", "stat", "file", "diff", "cmp",
		"sort", "uniq", "cut", "tr", "jq", "yq", "echo", "printf", "test", "[", "realpath", "readlink", "dirname", "basename",
		"du", "df", "tree", "bat", "od", "hexdump", "xxd", "strings", "sha1sum", "sha256sum", "shasum", "md5", "md5sum",
		"cksum", "which", "type", "whereis", "cd", "pushd", "popd", "true", "false", "mkdir", "touch", "column", "nl", "fold",
		"rev", "comm", "join", "paste", "expand", "unexpand", "fmt", "pwd", "env", "command", "time", "nice", "nohup",
		"timeout", "sudo", "doas", "exec", "xargs", "find", "git", "sed", "go", "make", "npm", "pnpm", "yarn", "cargo",
	}
	gitCloneValues   = []string{"-b", "--branch", "-o", "--origin", "--depth", "-c", "--config", "--reference", "--separate-git-dir", "-u", "--upload-pack", "-j", "--jobs", "--filter", "--shallow-since", "--shallow-exclude", "--bundle-uri", "--server-option", "--template"}
	findOutputs      = []string{"-printf", "-fprint", "-fprint0", "-fprintf", "-ls", "-fls"}
	gitOutputOptions = []string{"--output", "-o", "-O"}
	sedWriteCommand  = regexp.MustCompile(`(?m)(?:^|[;{}\s/0-9$])[wW][ \t]+([^;\n]+)`)
	readOnlyGit      = []string{
		"log", "diff", "show", "rev-parse", "merge-base", "blame", "annotate", "ls-files", "ls-tree", "grep", "status", "shortlog",
		"describe", "cat-file", "rev-list", "name-rev", "show-ref", "diff-tree", "diff-files", "diff-index", "for-each-ref",
		"whatchanged", "range-diff", "count-objects", "check-ignore", "check-attr", "cherry",
	}
	findStartOptions = []string{"-H", "-L", "-P"}
	findFollows      = []string{"-L", "-follow"}
)

type wordState int

const (
	wordKnown wordState = iota
	wordOpaque
	wordUnknown
)

const vanished = "\x01"

type callForm struct {
	words  []string
	source []int
}

type callForms struct {
	forms  []callForm
	states []wordState
}

type reachedCommand struct {
	start, end int
	words      []string
}

type analysis struct {
	command  string
	e        *expander
	root     string
	out      *domain.Classification
	fedFrom  map[*syntax.CallExpr]*syntax.CallExpr
	realRoot string
	links    []string
	sawGit   bool
}

func analyze(command string, file *syntax.File, e *expander, root string, out *domain.Classification) {
	a := &analysis{command: command, e: e, root: root, out: out, fedFrom: map[*syntax.CallExpr]*syntax.CallExpr{}}
	if real, ok := contain.RealPath(filepath.Clean(root)); ok && real != filepath.Clean(root) {
		a.realRoot = real
	}
	out.RealRoot = a.realRoot
	syntax.Walk(file, func(node syntax.Node) bool {
		if pipe, ok := node.(*syntax.BinaryCmd); ok && (pipe.Op == syntax.Pipe || pipe.Op == syntax.PipeAll) {
			if left, right := lastCall(pipe.X), firstCall(pipe.Y); left != nil && right != nil {
				a.fedFrom[right] = left
			}
		}
		return true
	})
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.CallExpr:
			a.call(n)
		case *syntax.Redirect:
			a.redirect(n)
		}
		return true
	})
	out.UnclearWord = out.UnclearWord || e.unclear
	if a.sawGit {
		for name := range e.assigned {
			out.GitNested = out.GitNested || domain.GitProgramVariable(name)
		}
		for name := range e.unknown {
			out.GitNested = out.GitNested || domain.GitProgramVariable(name)
		}
		for name := range e.opaque {
			out.GitNested = out.GitNested || domain.GitProgramVariable(name)
		}
	}
}

func lastCall(s *syntax.Stmt) *syntax.CallExpr {
	switch c := s.Cmd.(type) {
	case *syntax.CallExpr:
		return c
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			return lastCall(c.Y)
		}
	}
	return nil
}

func firstCall(s *syntax.Stmt) *syntax.CallExpr {
	switch c := s.Cmd.(type) {
	case *syntax.CallExpr:
		return c
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			return firstCall(c.X)
		}
	}
	return nil
}

func (a *analysis) failed(w syntax.Node) {
	if a.e.baseFailed && a.e.cdOpaque != nil {
		a.unclear(a.e.cdOpaque)
		return
	}
	a.unclear(w)
}

func (a *analysis) unclear(w syntax.Node) {
	if !a.out.UnclearWord {
		a.out.UnclearWord = true
		a.out.Unclear = sourceText(a.command, w)
	}
}

func (a *analysis) forms(args []*syntax.Word) callForms {
	f := callForms{forms: []callForm{{}}}
	for i, w := range args {
		fields, alternatives, state := a.e.callWord(w)
		f.states = append(f.states, state)
		if len(fields) > 0 {
			alternatives = []string{strings.Join(fields, "\x02")}
		}
		if len(f.forms)*len(alternatives) > maxCallForms {
			a.unclear(w)
			alternatives = []string{""}
		}
		next := make([]callForm, 0, len(f.forms)*len(alternatives))
		for _, form := range f.forms {
			for _, alt := range alternatives {
				grown := callForm{words: slices.Clone(form.words), source: slices.Clone(form.source)}
				if alt != vanished {
					for field := range strings.SplitSeq(alt, "\x02") {
						grown.words = append(grown.words, field)
						grown.source = append(grown.source, i)
					}
				}
				next = append(next, grown)
			}
		}
		f.forms = next
	}
	return f
}

func (e *expander) callWord(w *syntax.Word) (fields, alternatives []string, state wordState) {
	if text, ok := wordText(w); ok && !strings.ContainsAny(text, "{") {
		return []string{text}, nil, wordKnown
	}
	values, ok := e.word(w, false, false)
	switch {
	case !ok:
		return []string{""}, nil, wordUnknown
	case isOpaque(values):
		return []string{""}, nil, wordOpaque
	}
	braces := slices.ContainsFunc(w.Parts, func(p syntax.WordPart) bool { _, ok := p.(*syntax.BraceExp); return ok })
	quoted := slices.ContainsFunc(w.Parts, func(p syntax.WordPart) bool {
		switch p.(type) {
		case *syntax.DblQuoted, *syntax.SglQuoted:
			return true
		}
		return false
	})
	out := make([]string, 0, len(values))
	for _, v := range values {
		text := unescapeGlob(v)
		switch {
		case hasGlob(v):
			text = ""
		case text == "" && !quoted:
			text = vanished
		}
		if !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	if braces {
		return slices.DeleteFunc(out, func(text string) bool { return text == vanished }), nil, wordKnown
	}
	if len(out) == 1 {
		return out, nil, wordKnown
	}
	return nil, out, wordKnown
}

func reach(words []string) []reachedCommand {
	var out []reachedCommand
	for _, c := range domain.Unwrap(words).Commands {
		for j := range words {
			if len(c) > 0 && &words[j] == &c[0] {
				out = append(out, reachedCommand{start: j, end: j + len(c), words: c})
				break
			}
		}
	}
	return out
}

type textTarget struct {
	text    string
	tree    bool
	at      uint
	implied bool
}

type linkUse struct {
	source, dest int
	text         string
}

type callUse struct {
	forbidden, deleted, written, trees, passed map[int]bool
	dests                                      [][2]int
	destTree                                   bool
	texts                                      []textTarget
	links                                      []linkUse
	deletesUnseen, deletesOutside              bool
}

func (a *analysis) call(n *syntax.CallExpr) {
	if len(n.Args) == 0 {
		return
	}
	f := a.forms(n.Args)
	use := callUse{forbidden: map[int]bool{}, deleted: map[int]bool{}, written: map[int]bool{}, trees: map[int]bool{}, passed: map[int]bool{}}
	starts := map[int]bool{}
	for _, form := range f.forms {
		if len(form.words) == 0 {
			continue
		}
		a.out.Calls = append(a.out.Calls, form.words)
		reached := reach(form.words)
		for _, c := range reached {
			starts[form.source[c.start]] = true
			a.use(n, form, c, reached, &use)
		}
	}
	a.out.DeletesUnseen = a.out.DeletesUnseen || use.deletesUnseen
	a.out.DeletesOutside = a.out.DeletesOutside || use.deletesOutside
	found := map[int][]string{}
	linkWords := map[int]bool{}
	for _, l := range use.links {
		linkWords[l.dest] = true
		linkWords[l.source] = true
	}
	for k, w := range n.Args {
		if starts[k] && f.states[k] == wordKnown {
			if text, ok := wordText(w); ok && !strings.Contains(text, "/") {
				continue
			}
		}
		paths, opaque, ok := a.e.paths(w)
		switch {
		case !ok:
			a.failed(w)
		case opaque && use.deleted[k]:
			a.out.DeletesOutside = true
		case opaque && use.forbidden[k]:
			a.unclear(w)
		case use.deleted[k] && anyOutside(paths, a.root):
			a.out.DeletesOutside = true
		}
		if !linkWords[k] && a.throughLink(paths) {
			a.unclear(w)
		}
		switch {
		case use.trees[k]:
			a.out.Trees = append(a.out.Trees, paths...)
		case use.written[k]:
			a.out.Writes = append(a.out.Writes, paths...)
		case use.passed[k]:
			a.out.Passed = append(a.out.Passed, paths...)
		}
		found[k] = paths
		a.out.Paths = append(a.out.Paths, paths...)
	}
	for _, target := range use.texts {
		paths, ok := a.e.textPaths(target.text, target.at)
		if !ok || target.text == "" {
			a.failed(n)
		}
		if a.throughLink(paths) {
			a.unclear(n)
		}
		if target.tree {
			a.out.Trees = append(a.out.Trees, paths...)
		} else {
			a.out.Writes = append(a.out.Writes, paths...)
		}
		if !target.implied {
			a.out.Paths = append(a.out.Paths, paths...)
		}
	}
	for _, pair := range use.dests {
		for _, dest := range found[pair[0]] {
			if info, err := os.Stat(dest); err != nil || !info.IsDir() {
				continue
			}
			for _, src := range found[pair[1]] {
				joined := filepath.Join(dest, filepath.Base(src))
				if use.destTree {
					a.out.Trees = append(a.out.Trees, joined)
				} else {
					a.out.Writes = append(a.out.Writes, joined)
				}
			}
		}
	}
	for _, l := range use.links {
		a.link(found, l)
	}
}

func (a *analysis) link(found map[int][]string, l linkUse) {
	dests := found[l.dest]
	relative := l.text != "" && !filepath.IsAbs(l.text) && !strings.HasPrefix(l.text, "~") && len(dests) > 0
	if !relative {
		a.out.Links = append(a.out.Links, found[l.source]...)
	}
	for _, dest := range dests {
		dest = filepath.Clean(dest)
		if relative {
			folder := filepath.Dir(dest)
			if info, err := os.Stat(dest); err == nil && info.IsDir() {
				folder = dest
			}
			a.out.Links = append(a.out.Links, withReal(filepath.Join(folder, l.text))...)
		}
		a.links = append(a.links, dest)
	}
}

func (a *analysis) throughLink(paths []string) bool {
	return slices.ContainsFunc(paths, func(p string) bool {
		return slices.ContainsFunc(a.links, func(link string) bool {
			return strings.HasPrefix(filepath.Clean(p), link+string(filepath.Separator))
		})
	})
}

func (a *analysis) use(n *syntax.CallExpr, form callForm, c reachedCommand, reached []reachedCommand, use *callUse) {
	words := form.words
	program := domain.ProgramKey(c.words[0])
	source := func(j int) int { return form.source[j] }
	use.forbidden[source(c.start)] = true
	forbidAll := func() {
		for j := c.start; j < c.end; j++ {
			use.forbidden[source(j)] = true
		}
	}
	switch {
	case slices.Contains(argumentRunners, program), slices.Contains(fileWriters, program):
		forbidAll()
	case program == "sed" && (editsInPlace(c.words[1:]) || len(sedWriteTargets(c.words)) > 0):
		forbidAll()
	case slices.ContainsFunc(inlineCodeRunners[program], func(flag string) bool { return slices.Contains(c.words[1:], flag) }):
		forbidAll()
	case program == "env" && slices.ContainsFunc(c.words[1:], func(w string) bool {
		return strings.HasPrefix(w, "-S") || strings.HasPrefix(w, "--split-string")
	}):
		forbidAll()
	case program == "find" && findRuns(c.words):
		forbidAll()
	case program == "git":
		a.sawGit = true
		sub := c.start + domain.GitSubcommandAt(c.words)
		if sub >= c.end || !slices.Contains(readOnlyGit, words[sub]) {
			forbidAll()
			break
		}
		for j := c.start; j <= sub; j++ {
			use.forbidden[source(j)] = true
		}
		for j := sub + 1; j < c.end; j++ {
			if words[j] == "" && (slices.Contains(gitOutputOptions, words[j-1]) || gitOutputPrefix(n.Args[source(j)])) {
				use.forbidden[source(j)] = true
			}
		}
	}
	if program == "env" {
		for _, w := range c.words[1:] {
			name, _, ok := strings.Cut(w, "=")
			if ok && domain.GitProgramVariable(name) && slices.ContainsFunc(reached, func(r reachedCommand) bool { return domain.GitCommand(r.words) }) {
				a.out.GitNested = true
			}
		}
	}
	if deletes(program, c.words) {
		forbidAll()
		for j := c.start + 1; j < c.end; j++ {
			use.deleted[source(j)] = true
		}
		if feeder, ok := a.appendedBy(c, reached); ok {
			a.fed(n, form, feeder, use)
		}
	}
	a.writes(program, n, form, c, use)
}

func gitOutputPrefix(w *syntax.Word) bool {
	if len(w.Parts) == 0 {
		return false
	}
	lit, ok := w.Parts[0].(*syntax.Lit)
	if !ok {
		return false
	}
	return strings.HasPrefix(lit.Value, "--output=") || lit.Value == "-o" || lit.Value == "-O" ||
		strings.HasPrefix(lit.Value, "-o") || strings.HasPrefix(lit.Value, "-O")
}

func (a *analysis) appendedBy(c reachedCommand, reached []reachedCommand) (reachedCommand, bool) {
	for _, outer := range reached {
		if outer.start < c.start && c.start < outer.end {
			if name := domain.ProgramKey(outer.words[0]); name == "xargs" || name == "find" {
				return outer, true
			}
		}
	}
	return reachedCommand{}, false
}

func (a *analysis) fed(n *syntax.CallExpr, form callForm, feeder reachedCommand, use *callUse) {
	if domain.ProgramKey(feeder.words[0]) == "find" {
		if !a.findInside(feeder.words, func(i int) *syntax.Word { return n.Args[form.source[feeder.start+i]] }) {
			use.deletesOutside = true
		}
		return
	}
	left, ok := a.fedFrom[n]
	if !ok {
		use.deletesUnseen = true
		return
	}
	lf := a.forms(left.Args)
	for _, form := range lf.forms {
		switch {
		case len(form.words) == 0 || domain.ProgramKey(form.words[0]) != "find" || findRuns(form.words) || findPrintsOther(form.words):
			use.deletesUnseen = true
			return
		case !a.findInside(form.words, func(i int) *syntax.Word { return left.Args[form.source[i]] }):
			use.deletesOutside = true
			return
		}
	}
	if len(lf.forms) == 0 {
		use.deletesUnseen = true
	}
}

func findRuns(words []string) bool {
	return slices.ContainsFunc(words[1:], func(w string) bool {
		return w == "-exec" || w == "-execdir" || w == "-ok" || w == "-okdir"
	})
}

func findPrintsOther(words []string) bool {
	return slices.ContainsFunc(words[1:], func(w string) bool { return slices.Contains(findOutputs, w) })
}

func (a *analysis) findInside(words []string, arg func(int) *syntax.Word) bool {
	if slices.ContainsFunc(words[1:], func(w string) bool { return slices.Contains(findFollows, w) }) {
		return false
	}
	i := 1
	for i < len(words) && (slices.Contains(findStartOptions, words[i]) || strings.HasPrefix(words[i], "-O")) {
		i++
	}
	for i < len(words) && words[i] == "-D" {
		i += 2
	}
	for ; i < len(words); i++ {
		w := words[i]
		if strings.HasPrefix(w, "-") || w == "(" || w == "!" {
			break
		}
		if w == "" {
			return false
		}
		found, opaque, ok := a.e.paths(arg(i))
		if !ok || opaque || anyOutside(found, a.root) {
			return false
		}
	}
	return true
}

type flagValues struct {
	indexes []int
	texts   []string
}

func valuesOf(c reachedCommand, short, long []string) flagValues {
	var out flagValues
	for j := c.start + 1; j < c.end; j++ {
		w := c.words[j-c.start]
		if w == "--" {
			break
		}
		for _, name := range long {
			if w == name && j+1 < c.end {
				out.indexes = append(out.indexes, j+1)
			}
			if value, ok := strings.CutPrefix(w, name+"="); ok {
				out.texts = append(out.texts, value)
			}
		}
		for _, name := range short {
			switch {
			case w == name && j+1 < c.end:
				out.indexes = append(out.indexes, j+1)
			case strings.HasPrefix(w, name) && len(w) > len(name) && !strings.HasPrefix(w, "--"):
				out.texts = append(out.texts, w[len(name):])
			}
		}
	}
	return out
}

func (use *callUse) mark(values flagValues, source func(int) int, at uint, tree bool) {
	for _, j := range values.indexes {
		if tree {
			use.trees[source(j)] = true
		} else {
			use.written[source(j)] = true
		}
	}
	for _, text := range values.texts {
		use.texts = append(use.texts, textTarget{text: text, tree: tree, at: at})
	}
}

func hasFlag(c reachedCommand, letters string, long ...string) bool {
	return slices.ContainsFunc(c.words[1:], func(w string) bool {
		if strings.HasPrefix(w, "--") {
			return slices.Contains(long, w)
		}
		return len(w) > 1 && w[0] == '-' && strings.ContainsAny(w[1:], letters)
	})
}

func (a *analysis) writes(program string, n *syntax.CallExpr, form callForm, c reachedCommand, use *callUse) {
	source := func(j int) int { return form.source[j] }
	at := n.Pos().Offset()
	operands := operandsOf(c)
	markAll := func(indexes []int) {
		for _, j := range indexes {
			use.written[source(j)] = true
		}
	}
	switch {
	case program == "tee", program == "truncate":
		markAll(operands)
	case program == "patch":
		markAll(operands)
		use.mark(valuesOf(c, []string{"-o"}, []string{"--output"}), source, at, false)
		use.mark(valuesOf(c, []string{"-d"}, []string{"--directory"}), source, at, true)
	case slices.Contains(modeWriters, program):
		if len(operands) > 1 && !slices.ContainsFunc(c.words, func(w string) bool { return strings.HasPrefix(w, "--reference") }) {
			markAll(operands[1:])
		} else {
			markAll(operands)
		}
	case slices.Contains(destWriters, program):
		a.destWrites(program, c, operands, source, at, use)
	case program == "sed" || program == "perl":
		if editsInPlace(c.words[1:]) {
			markAll(operands)
		}
		if program == "sed" {
			for _, target := range sedWriteTargets(c.words) {
				use.texts = append(use.texts, textTarget{text: target, at: at})
			}
		}
	case program == "dd":
		for _, j := range operands {
			if target, ok := strings.CutPrefix(c.words[j-c.start], "of="); ok {
				use.texts = append(use.texts, textTarget{text: target, at: at})
			}
		}
	case program == "curl":
		use.mark(valuesOf(c, []string{"-o"}, []string{"--output"}), source, at, false)
		use.mark(valuesOf(c, nil, []string{"--output-dir"}), source, at, true)
	case program == "wget":
		use.mark(valuesOf(c, []string{"-O"}, []string{"--output-document"}), source, at, false)
		use.mark(valuesOf(c, []string{"-P"}, []string{"--directory-prefix"}), source, at, true)
	case program == "tar":
		a.tarWrites(c, source, at, use)
	case program == "unzip":
		use.mark(valuesOf(c, []string{"-d"}, nil), source, at, true)
	case program == "go":
		use.mark(valuesOf(c, []string{"-o"}, nil), source, at, true)
	case program == "git":
		a.gitWrites(c, source, at, use)
	case !slices.Contains(knownReaders, program) && !slices.Contains(fileWriters, program) && !deletes(program, c.words):
		for _, j := range operands {
			use.passed[source(j)] = true
		}
	}
}

func (a *analysis) destWrites(program string, c reachedCommand, operands []int, source func(int) int, at uint, use *callUse) {
	recursive := program == "cp" && hasFlag(c, "rRa", "--recursive", "--archive") ||
		program == "rsync" && hasFlag(c, "ra", "--recursive", "--archive")
	symbolic := program == "ln" && hasFlag(c, "s", "--symbolic") || program == "cp" && hasFlag(c, "s", "--symbolic-link")
	target := valuesOf(c, []string{"-t"}, []string{"--target-directory"})
	use.mark(target, source, at, recursive)
	targets := operands
	if program != "mv" && len(operands) > 0 && len(target.indexes)+len(target.texts) == 0 {
		targets = operands[len(operands)-1:]
	}
	for _, j := range targets {
		if recursive {
			use.trees[source(j)] = true
		} else {
			use.written[source(j)] = true
		}
	}
	use.destTree = use.destTree || recursive
	if len(operands) > 1 {
		dest := operands[len(operands)-1]
		for _, src := range operands[:len(operands)-1] {
			use.dests = append(use.dests, [2]int{source(dest), source(src)})
			if symbolic {
				use.links = append(use.links, linkUse{source: source(src), dest: source(dest), text: c.words[src-c.start]})
			}
		}
	}
	if symbolic && len(operands) == 1 {
		use.links = append(use.links, linkUse{source: source(operands[0]), dest: -1, text: c.words[operands[0]-c.start]})
	}
}

func (a *analysis) tarWrites(c reachedCommand, source func(int) int, at uint, use *callUse) {
	if len(c.words) < 2 {
		return
	}
	first := c.words[1]
	create := hasFlag(c, "c", "--create") || !strings.HasPrefix(first, "-") && strings.Contains(first, "c")
	extract := hasFlag(c, "x", "--extract", "--get") || !strings.HasPrefix(first, "-") && strings.Contains(first, "x")
	if create {
		use.mark(valuesOf(c, []string{"-f"}, []string{"--file"}), source, at, false)
		for j := c.start + 1; j+1 < c.end; j++ {
			w := c.words[j-c.start]
			oldStyle := j == c.start+1 && !strings.HasPrefix(w, "-")
			if (oldStyle || len(w) > 2 && w[0] == '-' && w[1] != '-') && strings.HasSuffix(w, "f") {
				use.written[source(j+1)] = true
			}
		}
	}
	if extract {
		use.mark(valuesOf(c, []string{"-C"}, []string{"--directory"}), source, at, true)
	}
}

func (a *analysis) gitWrites(c reachedCommand, source func(int) int, at uint, use *callUse) {
	use.mark(valuesOf(c, nil, []string{"--output"}), source, at, false)
	sub := c.start + domain.GitSubcommandAt(c.words)
	if sub >= c.end {
		return
	}
	rest := c.words[sub-c.start+1:]
	switch c.words[sub-c.start] {
	case "clone":
		var plain []int
		for j := sub + 1; j < c.end; j++ {
			w := c.words[j-c.start]
			switch {
			case slices.Contains(gitCloneValues, w):
				j++
			case strings.HasPrefix(w, "-"):
			default:
				plain = append(plain, j)
			}
		}
		if len(plain) > 1 {
			use.trees[source(plain[1])] = true
		}
	case "config":
		if !domain.GitConfigWrites(rest) {
			return
		}
		file := valuesOf(c, []string{"-f"}, []string{"--file"})
		switch {
		case len(file.indexes)+len(file.texts) > 0:
			use.mark(file, source, at, false)
		case slices.Contains(rest, "--global"):
			use.texts = append(use.texts, textTarget{text: "~/.gitconfig", at: at, implied: true})
		case slices.Contains(rest, "--system"):
			use.texts = append(use.texts, textTarget{text: "/etc/gitconfig", at: at, implied: true})
		case !domain.HarmlessGitKey(domain.GitConfigKey(rest)):
			use.texts = append(use.texts, textTarget{text: ".git/config", at: at, implied: true})
		}
	}
}

func sedWriteTargets(words []string) []string {
	var scripts []string
	explicit := false
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "-e" || w == "--expression":
			explicit = true
			if i+1 < len(words) {
				scripts = append(scripts, words[i+1])
				i++
			}
		case strings.HasPrefix(w, "--expression="):
			explicit = true
			scripts = append(scripts, strings.TrimPrefix(w, "--expression="))
		case w == "-f" || w == "--file":
			explicit = true
			i++
		}
	}
	if !explicit {
		for _, w := range words[1:] {
			if !strings.HasPrefix(w, "-") {
				scripts = append(scripts, w)
				break
			}
		}
	}
	var out []string
	for _, script := range scripts {
		for _, m := range sedWriteCommand.FindAllStringSubmatch(script, -1) {
			out = append(out, strings.TrimSpace(m[1]))
		}
	}
	return out
}

func operandsOf(c reachedCommand) []int {
	var out []int
	ended := false
	for j := c.start + 1; j < c.end; j++ {
		w := c.words[j-c.start]
		if w == "--" && !ended {
			ended = true
			continue
		}
		if ended || !strings.HasPrefix(w, "-") {
			out = append(out, j)
		}
	}
	return out
}

func editsInPlace(args []string) bool {
	return slices.ContainsFunc(args, func(w string) bool {
		return strings.HasPrefix(w, "--in-place") || len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.ContainsAny(w[1:], "iI")
	})
}

func (a *analysis) redirect(r *syntax.Redirect) {
	writes := writesTo(r.Op)
	if r.Op == syntax.DplOut {
		text, ok := wordText(r.Word)
		if ok && (text == "-" || text != "" && strings.Trim(text, "0123456789") == "") {
			return
		}
		writes = true
	} else if !readsWord(r.Op) {
		return
	}
	found, opaque, ok := a.e.paths(r.Word)
	switch {
	case !ok:
		a.failed(r.Word)
	case opaque && writes:
		a.unclear(r.Word)
	}
	if a.throughLink(found) {
		a.unclear(r.Word)
	}
	if writes {
		a.out.Writes = append(a.out.Writes, found...)
	}
	a.out.Paths = append(a.out.Paths, found...)
}
