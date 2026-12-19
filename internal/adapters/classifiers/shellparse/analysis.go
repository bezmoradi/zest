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
	fileWriters = []string{"tee", "cp", "mv", "install", "ln", "dd", "truncate", "rsync", "sed", "perl", "chmod", "chown", "chgrp", "patch"}
	destWriters = []string{"cp", "mv", "install", "ln", "rsync"}
	inPlace     = []string{"sed", "perl"}
	readOnlyGit = []string{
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

type callUse struct {
	forbidden, deleted, written map[int]bool
	dests                       [][2]int
	ddTargets                   []string
	deletesUnseen               bool
}

func (a *analysis) call(n *syntax.CallExpr) {
	if len(n.Args) == 0 {
		return
	}
	f := a.forms(n.Args)
	use := callUse{forbidden: map[int]bool{}, deleted: map[int]bool{}, written: map[int]bool{}}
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
	if use.deletesUnseen {
		a.out.DeletesOutside = true
	}
	written := map[int][]string{}
	for k, w := range n.Args {
		if starts[k] && f.states[k] == wordKnown {
			if text, ok := wordText(w); ok && !strings.Contains(text, "/") {
				continue
			}
		}
		found, opaque, ok := a.e.paths(w)
		switch {
		case !ok:
			a.unclear(w)
		case opaque && use.deleted[k]:
			a.out.DeletesOutside = true
		case opaque && use.forbidden[k]:
			a.unclear(w)
		case use.deleted[k] && anyOutside(found, a.root):
			a.out.DeletesOutside = true
		}
		if use.written[k] {
			a.out.Writes = append(a.out.Writes, found...)
		}
		written[k] = found
		a.out.Paths = append(a.out.Paths, found...)
	}
	for _, target := range use.ddTargets {
		found, ok := a.e.textPaths(target)
		if !ok || target == "" {
			a.unclear(n)
		}
		a.out.Writes = append(a.out.Writes, found...)
		a.out.Paths = append(a.out.Paths, found...)
	}
	for _, pair := range use.dests {
		for _, dest := range written[pair[0]] {
			if info, err := os.Stat(dest); err != nil || !info.IsDir() {
				continue
			}
			for _, src := range written[pair[1]] {
				a.out.Writes = append(a.out.Writes, filepath.Join(dest, filepath.Base(src)))
			}
		}
	}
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
	case slices.ContainsFunc(inlineCodeRunners[program], func(flag string) bool { return slices.Contains(c.words[1:], flag) }):
		forbidAll()
	case program == "env" && slices.ContainsFunc(c.words[1:], func(w string) bool {
		return strings.HasPrefix(w, "-S") || strings.HasPrefix(w, "--split-string")
	}):
		forbidAll()
	case program == "find" && findRuns(c.words):
		forbidAll()
	case program == "git":
		sub := c.start + domain.GitSubcommandAt(c.words)
		if sub >= c.end || !slices.Contains(readOnlyGit, words[sub]) {
			forbidAll()
			break
		}
		for j := c.start; j <= sub; j++ {
			use.forbidden[source(j)] = true
		}
	}
	if deletes(program, c.words) {
		forbidAll()
		for j := c.start + 1; j < c.end; j++ {
			use.deleted[source(j)] = true
		}
		if feeder, ok := a.appendedBy(c, reached); ok && !a.deletesInside(n, form, feeder) {
			use.deletesUnseen = true
		}
	}
	a.writes(program, c, source, use)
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

func (a *analysis) deletesInside(n *syntax.CallExpr, form callForm, feeder reachedCommand) bool {
	if domain.ProgramKey(feeder.words[0]) == "find" {
		return a.findInside(feeder.words, func(i int) *syntax.Word { return n.Args[form.source[feeder.start+i]] })
	}
	left, ok := a.fedFrom[n]
	if !ok {
		return false
	}
	lf := a.forms(left.Args)
	for _, form := range lf.forms {
		if len(form.words) == 0 || domain.ProgramKey(form.words[0]) != "find" || findRuns(form.words) ||
			!a.findInside(form.words, func(i int) *syntax.Word { return left.Args[form.source[i]] }) {
			return false
		}
	}
	return len(lf.forms) > 0
}

func findRuns(words []string) bool {
	return slices.ContainsFunc(words[1:], func(w string) bool {
		return w == "-exec" || w == "-execdir" || w == "-ok" || w == "-okdir"
	})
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

func (a *analysis) writes(program string, c reachedCommand, source func(int) int, use *callUse) {
	operands := operandsOf(c)
	switch {
	case program == "tee", program == "truncate":
		for _, j := range operands {
			use.written[source(j)] = true
		}
	case slices.Contains(destWriters, program):
		targets := operands
		if program != "mv" && len(operands) > 0 {
			targets = operands[len(operands)-1:]
		}
		for j := c.start + 1; j+1 < c.end; j++ {
			if c.words[j-c.start] == "-t" || c.words[j-c.start] == "--target-directory" {
				targets = append(targets, j+1)
			}
		}
		for _, j := range targets {
			use.written[source(j)] = true
		}
		if len(operands) > 1 {
			dest := operands[len(operands)-1]
			for _, src := range operands[:len(operands)-1] {
				use.dests = append(use.dests, [2]int{source(dest), source(src)})
			}
		}
	case slices.Contains(inPlace, program) && editsInPlace(c.words[1:]):
		for _, j := range operands {
			use.written[source(j)] = true
		}
	case program == "dd":
		for _, j := range operands {
			if target, ok := strings.CutPrefix(c.words[j-c.start], "of="); ok {
				use.ddTargets = append(use.ddTargets, target)
			}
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
	if !readsWord(r.Op) {
		return
	}
	found, opaque, ok := a.e.paths(r.Word)
	switch {
	case !ok:
		a.unclear(r.Word)
	case opaque && writesTo(r.Op):
		a.unclear(r.Word)
	}
	if writesTo(r.Op) {
		a.out.Writes = append(a.out.Writes, found...)
	}
	a.out.Paths = append(a.out.Paths, found...)
}
