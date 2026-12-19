package shellparse

import (
	"os"
	"path/filepath"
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
		"curl", "wget", "tar", "unzip", "link",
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
	gitInitValues    = []string{"--template", "--separate-git-dir", "-b", "--initial-branch", "--object-format", "--ref-format"}
	findOutputs      = []string{"-printf", "-fprint", "-fprint0", "-fprintf", "-ls", "-fls"}
	gitOutputOptions = []string{"--output", "-o", "-O"}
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
	passed  bool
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
	hardLinks                                  []int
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
		switch {
		case target.passed:
			a.out.Passed = append(a.out.Passed, paths...)
		case target.tree:
			a.out.Trees = append(a.out.Trees, paths...)
		default:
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
	for _, k := range use.hardLinks {
		a.out.HardLinks = append(a.out.HardLinks, found[k]...)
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
	var letters strings.Builder
	for _, name := range short {
		letters.WriteString(strings.TrimPrefix(name, "-"))
	}
	var out flagValues
	add := func(text string) {
		if text != "-" {
			out.texts = append(out.texts, text)
		}
	}
	for j := c.start + 1; j < c.end; j++ {
		w := c.words[j-c.start]
		if w == "--" {
			break
		}
		if strings.HasPrefix(w, "--") {
			name, value, attached := strings.Cut(w, "=")
			if !slices.ContainsFunc(long, func(full string) bool { return abbreviates(name, full) }) {
				continue
			}
			switch {
			case attached:
				add(value)
			case j+1 < c.end:
				out.indexes = append(out.indexes, j+1)
			}
			continue
		}
		if len(w) < 2 || w[0] != '-' {
			continue
		}
		if at := strings.IndexAny(w[1:], letters.String()); letters.Len() > 0 && at >= 0 {
			switch rest := w[at+2:]; {
			case rest != "":
				add(rest)
			case j+1 < c.end:
				out.indexes = append(out.indexes, j+1)
			}
		}
	}
	return out
}

func abbreviates(word, full string) bool {
	return len(word) > len("--") && strings.HasPrefix(full, word)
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
		recursive := hasFlag(c, "R", "--recursive")
		for _, j := range operands {
			if recursive {
				use.trees[source(j)] = true
			} else {
				use.written[source(j)] = true
			}
		}
	case program == "link":
		if len(operands) > 0 {
			use.hardLinks = append(use.hardLinks, source(operands[0]))
		}
		markAll(operands[min(1, len(operands)):])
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
		use.mark(valuesOf(c, []string{"-o", "-D", "-c"}, []string{"--output", "--dump-header", "--cookie-jar", "--trace", "--trace-ascii", "--stderr"}), source, at, false)
		use.mark(valuesOf(c, nil, []string{"--output-dir"}), source, at, true)
	case program == "wget":
		use.mark(valuesOf(c, []string{"-O", "-o", "-a"}, []string{"--output-document", "--output-file", "--append-output"}), source, at, false)
		use.mark(valuesOf(c, []string{"-P"}, []string{"--directory-prefix"}), source, at, true)
	case program == "tar":
		a.tarWrites(c, source, at, use)
	case program == "unzip":
		use.mark(valuesOf(c, []string{"-d"}, nil), source, at, true)
	case program == "go":
		use.mark(goOutput(c), source, at, true)
	case program == "git":
		a.gitWrites(c, source, at, use)
	case !slices.Contains(knownReaders, program) && !slices.Contains(fileWriters, program) && !deletes(program, c.words):
		for _, j := range operands {
			use.passed[source(j)] = true
		}
		for _, value := range attachedValues(c, operands) {
			use.texts = append(use.texts, textTarget{text: value, at: at, implied: true, passed: true})
		}
	}
}

func goOutput(c reachedCommand) flagValues {
	var out flagValues
	for j := c.start + 1; j < c.end; j++ {
		w := c.words[j-c.start]
		if w == "-o" || w == "--o" {
			if j+1 < c.end {
				out.indexes = append(out.indexes, j+1)
			}
			continue
		}
		for _, name := range []string{"-o=", "--o="} {
			if value, ok := strings.CutPrefix(w, name); ok {
				out.texts = append(out.texts, value)
			}
		}
	}
	return out
}

func attachedValues(c reachedCommand, operands []int) []string {
	var out []string
	for j := c.start + 1; j < c.end; j++ {
		w := c.words[j-c.start]
		if slices.Contains(operands, j) || len(w) < 3 || w[0] != '-' {
			continue
		}
		value := w[2:]
		if strings.HasPrefix(w, "--") {
			_, value, _ = strings.Cut(w, "=")
		} else if _, after, ok := strings.Cut(w, "="); ok {
			value = after
		}
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func (a *analysis) destWrites(program string, c reachedCommand, operands []int, source func(int) int, at uint, use *callUse) {
	recursive := program == "cp" && hasFlag(c, "rRa", "--recursive", "--archive") ||
		program == "rsync" && hasFlag(c, "ra", "--recursive", "--archive")
	symbolic := program == "ln" && hasFlag(c, "s", "--symbolic") || program == "cp" && hasFlag(c, "s", "--symbolic-link")
	hard := program == "ln" && !symbolic || program == "cp" && hasFlag(c, "l", "--link")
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
	if hard {
		sources := operands
		if len(operands) > 1 && len(target.indexes)+len(target.texts) == 0 {
			sources = operands[:len(operands)-1]
		}
		for _, j := range sources {
			use.hardLinks = append(use.hardLinks, source(j))
		}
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
	sub := c.start + domain.GitSubcommandAt(c.words)
	dir, moved := gitFolder(c.words[1 : min(sub, c.end)-c.start])
	mark := func(values flagValues, tree bool) {
		if moved {
			values = values.from(dir, c)
		}
		use.mark(values, source, at, tree)
	}
	implied := func(text string) {
		if moved && !filepath.IsAbs(text) && !strings.HasPrefix(text, "~") {
			text = filepath.Join(dir, text)
		}
		use.texts = append(use.texts, textTarget{text: text, at: at, implied: true})
	}
	mark(valuesOf(c, nil, []string{"--output"}), false)
	if sub >= c.end {
		return
	}
	rest := c.words[sub-c.start+1:]
	operand := func(values []string, skip int) []int {
		var plain []int
		for j := sub + 1 + skip; j < c.end; j++ {
			w := c.words[j-c.start]
			switch {
			case slices.Contains(values, w):
				j++
			case strings.HasPrefix(w, "-"):
			default:
				plain = append(plain, j)
			}
		}
		return plain
	}
	switch c.words[sub-c.start] {
	case "clone":
		if plain := operand(gitCloneValues, 0); len(plain) > 1 {
			mark(flagValues{indexes: plain[1:2]}, true)
		}
		mark(valuesOf(c, nil, []string{"--separate-git-dir"}), true)
	case "init":
		if plain := operand(gitInitValues, 0); len(plain) > 0 {
			mark(flagValues{indexes: plain[:1]}, true)
		}
		mark(valuesOf(c, nil, []string{"--separate-git-dir"}), true)
	case "format-patch":
		mark(valuesOf(c, []string{"-o"}, []string{"--output-directory"}), true)
	case "archive":
		mark(valuesOf(c, []string{"-o"}, nil), false)
	case "bundle":
		if len(rest) > 0 && rest[0] == "create" {
			if plain := operand(nil, 1); len(plain) > 0 {
				mark(flagValues{indexes: plain[:1]}, false)
			}
		}
	case "config":
		if !domain.GitConfigWrites(rest) {
			return
		}
		file := valuesOf(c, []string{"-f"}, []string{"--file"})
		switch {
		case len(file.indexes)+len(file.texts) > 0:
			mark(file, false)
		case slices.ContainsFunc(rest, func(w string) bool { return abbreviates(w, "--global") }):
			implied("~/.gitconfig")
		case slices.ContainsFunc(rest, func(w string) bool { return abbreviates(w, "--system") }):
			implied("/etc/gitconfig")
		case !domain.HarmlessGitKey(domain.GitConfigKey(rest)):
			implied(".git/config")
		}
	}
}

func gitFolder(options []string) (string, bool) {
	dir, moved := "", false
	for i := 0; i+1 < len(options); i++ {
		if options[i] != "-C" {
			continue
		}
		i++
		moved = true
		if next := options[i]; filepath.IsAbs(next) || strings.HasPrefix(next, "~") || dir == "" {
			dir = next
		} else {
			dir = filepath.Join(dir, next)
		}
	}
	return dir, moved
}

func (v flagValues) from(dir string, c reachedCommand) flagValues {
	var out flagValues
	for _, text := range append(slices.Clone(v.texts), indexTexts(v.indexes, c)...) {
		if text != "" && !filepath.IsAbs(text) && !strings.HasPrefix(text, "~") {
			text = filepath.Join(dir, text)
		}
		out.texts = append(out.texts, text)
	}
	return out
}

func indexTexts(indexes []int, c reachedCommand) []string {
	out := make([]string, 0, len(indexes))
	for _, j := range indexes {
		out = append(out, c.words[j-c.start])
	}
	return out
}

func sedWriteTargets(words []string) []string {
	var scripts []string
	explicit := false
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "--":
			i = len(words)
		case strings.HasPrefix(w, "--"):
			name, value, attached := strings.Cut(w, "=")
			switch {
			case abbreviates(name, "--expression"):
				explicit = true
				if !attached && i+1 < len(words) {
					i++
					value = words[i]
				}
				scripts = append(scripts, value)
			case abbreviates(name, "--file"):
				explicit = true
				if !attached {
					i++
				}
			}
		case len(w) > 1 && w[0] == '-':
			for k := 1; k < len(w); k++ {
				switch w[k] {
				case 'e':
					explicit = true
					value := w[k+1:]
					if value == "" && i+1 < len(words) {
						i++
						value = words[i]
					}
					scripts = append(scripts, value)
				case 'f':
					explicit = true
					if k+1 == len(w) {
						i++
					}
				case 'i', 'I', 'l':
				default:
					continue
				}
				break
			}
		}
	}
	if !explicit {
		for _, w := range words[1:] {
			if w != "" && !strings.HasPrefix(w, "-") {
				scripts = append(scripts, w)
				break
			}
		}
	}
	var out []string
	for _, script := range scripts {
		targets, ok := sedScriptWrites(script)
		if !ok {
			return []string{""}
		}
		out = append(out, targets...)
	}
	return out
}

type sedReader struct {
	text string
	at   int
}

func (r *sedReader) more() bool { return r.at < len(r.text) }

func (r *sedReader) peek() byte {
	if r.more() {
		return r.text[r.at]
	}
	return 0
}

func (r *sedReader) skip(set string) {
	for r.more() && strings.IndexByte(set, r.text[r.at]) >= 0 {
		r.at++
	}
}

func (r *sedReader) line() string {
	end := strings.IndexByte(r.text[r.at:], '\n')
	if end < 0 {
		end = len(r.text) - r.at
	}
	text := r.text[r.at : r.at+end]
	r.at += end
	return text
}

func (r *sedReader) until(stops string) {
	for r.more() && strings.IndexByte(stops, r.text[r.at]) < 0 {
		r.at++
	}
}

func (r *sedReader) delimited(delim byte) bool {
	for r.more() {
		c := r.text[r.at]
		r.at++
		switch c {
		case '\\':
			r.at++
		case delim:
			return true
		}
	}
	return false
}

func (r *sedReader) address() bool {
	switch c := r.peek(); {
	case c >= '0' && c <= '9':
		r.skip("0123456789")
		if r.peek() == '~' {
			r.at++
			r.skip("0123456789")
		}
	case c == '$':
		r.at++
	case c == '/':
		r.at++
		if !r.delimited('/') {
			return false
		}
		r.skip("IM")
	case c == '\\':
		r.at++
		delim := r.peek()
		r.at++
		if delim == 0 || !r.delimited(delim) {
			return false
		}
		r.skip("IM")
	}
	return true
}

const (
	sedBlanks      = " \t"
	sedSeparators  = " \t\n;"
	sedPlain       = "{}=dDgGhHxnNpPzF"
	sedNumbered    = "lqQL"
	sedLabelled    = ":btT"
	sedWholeLine   = "rRev"
	sedWriteFile   = "wW"
	sedText        = "aic"
	sedSubstFlags  = "gpiImMe0123456789"
	sedAddressMore = "+~"
)

func sedScriptWrites(script string) ([]string, bool) {
	r := &sedReader{text: script}
	var out []string
	for {
		r.skip(sedSeparators)
		if !r.more() {
			return out, true
		}
		if r.peek() == '#' {
			r.line()
			continue
		}
		if !r.address() {
			return nil, false
		}
		r.skip(sedBlanks)
		if r.peek() == ',' {
			r.at++
			r.skip(sedBlanks)
			if strings.IndexByte(sedAddressMore, r.peek()) >= 0 {
				r.at++
			}
			if !r.address() {
				return nil, false
			}
		}
		r.skip(sedBlanks + "!")
		if !r.more() {
			return nil, false
		}
		command := r.peek()
		r.at++
		switch {
		case strings.IndexByte(sedPlain, command) >= 0:
		case strings.IndexByte(sedNumbered, command) >= 0:
			r.skip(sedBlanks + "0123456789")
		case strings.IndexByte(sedLabelled, command) >= 0:
			r.until(";\n")
		case strings.IndexByte(sedWholeLine, command) >= 0:
			r.line()
		case strings.IndexByte(sedWriteFile, command) >= 0:
			out = append(out, strings.TrimLeft(r.line(), sedBlanks))
		case strings.IndexByte(sedText, command) >= 0:
			for strings.HasSuffix(r.line(), "\\") && r.more() {
				r.at++
			}
		case command == 's' || command == 'y':
			delim := r.peek()
			r.at++
			if delim == 0 || delim == '\n' || delim == '\\' || !r.delimited(delim) || !r.delimited(delim) {
				return nil, false
			}
			if command == 'y' {
				continue
			}
			r.skip(sedSubstFlags)
			if r.peek() == 'w' {
				r.at++
				out = append(out, strings.TrimLeft(r.line(), sedBlanks))
			}
		default:
			return nil, false
		}
	}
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
