package shellparse

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	tracePrompt  = "PS4"
	standardIn   = "0"
	bytesPerStep = 8
)

var (
	ownInputs       = []string{"/dev/stdin", "/dev/fd/0", "/proc/self/fd/0"}
	inShell         = []string{"builtin", "command", "noglob", "nocorrect", "-"}
	takesSubscripts = []string{"[", "declare", "export", "getopts", "let", "local", "mapfile", "printf", "read", "readarray", "readonly", "test", "typeset", "unset", "wait"}
	subscriptedName = regexp.MustCompile(`^(?:-v)?[A-Za-z_]\w*\[`)
	hiddenInIndex   = regexp.MustCompile("\\[[^\\]]*(?:\\$\\(|`)")
	hiddenCommand   = regexp.MustCompile("\\$\\(|`")
	numberTests     = []syntax.BinTestOperator{syntax.TsEql, syntax.TsNeq, syntax.TsLeq, syntax.TsGeq, syntax.TsLss, syntax.TsGtr}
)

type visit struct {
	text  string
	stdin domain.Input
}

type walker struct {
	effort  *domain.Effort
	script  domain.Script
	home    string
	homeSet bool
	text    string
	depth   int

	calls   []domain.Call
	tooDeep bool
	garbled bool

	functions *domain.Functions
	aliases   map[string][]string
	redirects []string
	startups  []string
	running   map[string]bool
	visited   map[visit]bool
	learned   bool

	evaluates bool
	traces    bool
	hidden    []string
}

func (w *walker) read(file *syntax.File) {
	w.traces = strings.Contains(w.script.Text, tracePrompt)
	w.functions, w.aliases = &domain.Functions{Bodies: map[string][]string{}, Outer: w.script.Functions}, map[string][]string{}
	for w.learned = true; w.learned && !w.effort.Spent(); {
		w.text, w.depth, w.learned = w.script.Text, w.script.Depth, false
		w.calls, w.hidden, w.redirects, w.startups, w.running, w.visited = nil, nil, nil, nil, map[string]bool{}, map[visit]bool{}
		w.walk(file, w.script.Stdin)
		w.readHidden()
	}
}

func (w *walker) readHidden() {
	read := map[string]bool{}
	for i := 0; i < len(w.hidden) && w.effort.Spend(1); i++ {
		text := w.hidden[i]
		if !read[text] && (w.traces || w.evaluates && hiddenInIndex.MatchString(text)) {
			read[text] = true
			w.nested(domain.ExpandedText(text), domain.Input{})
		}
	}
}

func (w *walker) walk(node syntax.Node, stdin domain.Input) {
	syntax.Walk(node, func(n syntax.Node) bool {
		if n == nil || !w.effort.Spend(1) {
			return false
		}
		switch x := n.(type) {
		case *syntax.Stmt:
			w.statement(x, stdin)
			return false
		case *syntax.BinaryCmd:
			if x.Op != syntax.Pipe && x.Op != syntax.PipeAll {
				return true
			}
			w.walk(x.X, stdin)
			w.walk(x.Y, w.printed(x.X))
			return false
		case *syntax.CallExpr:
			for _, a := range x.Assigns {
				w.walk(a, stdin)
			}
			for _, arg := range x.Args {
				w.walk(arg, stdin)
			}
			w.call(x, stdin)
			return false
		case *syntax.FuncDecl:
			if x.Name != nil {
				w.define(w.functions.Bodies, x.Name.Value, w.written(x.Body))
			}
		case *syntax.Assign:
			if x.Name != nil && x.Name.Value == homeVariable && !x.Naked {
				w.forgetsHome()
			}
			if file := domain.StartupFile(w.assignment(x)); file != "" {
				w.startups = append(w.startups, file)
			}
		case *syntax.Word:
			w.notes(x)
		}
		w.evaluates = w.evaluates || evaluatesText(n)
		return true
	})
}

func evaluatesText(node syntax.Node) bool {
	switch x := node.(type) {
	case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop, *syntax.LetClause:
		return true
	case *syntax.Assign:
		return x.Index != nil
	case *syntax.ParamExp:
		return x.Index != nil || x.Slice != nil
	case *syntax.DeclClause:
		return true
	case *syntax.UnaryTest:
		return x.Op == syntax.TsVarSet
	case *syntax.BinaryTest:
		return slices.Contains(numberTests, x.Op)
	}
	return false
}

func (w *walker) assignment(a *syntax.Assign) string {
	switch {
	case a.Value == nil:
		return ""
	case a.Name == nil || a.Naked:
		return w.value(a.Value)
	}
	value := w.value(a.Value)
	written := a.Name.Value + "=" + domain.Written(value)
	if domain.Unread(value) {
		return domain.UnreadWord(written)
	}
	return written
}

func (w *walker) forgetsHome() {
	w.learned = w.learned || w.homeSet
	w.homeSet = false
}

func (w *walker) notes(word *syntax.Word) {
	if text := w.value(word); !domain.Unread(text) && hiddenCommand.MatchString(text) {
		w.hidden = append(w.hidden, text)
	}
}

func (w *walker) statement(s *syntax.Stmt, stdin domain.Input) {
	for _, r := range s.Redirs {
		for _, word := range []*syntax.Word{r.Word, r.Hdoc} {
			if word != nil {
				w.walk(word, stdin)
			}
		}
		if r.Word != nil && r.Hdoc == nil && r.Op != syntax.WordHdoc {
			w.redirects = append(w.redirects, w.value(r.Word))
		}
		switch input, redirects := w.redirected(r); {
		case !redirects || w.keepsInput(r):
		case stdin.Given && w.mayKeepInput(r):
			stdin.Partly = true
		default:
			stdin = input
		}
	}
	if s.Cmd != nil {
		w.walk(s.Cmd, stdin)
	}
}

func (w *walker) redirected(r *syntax.Redirect) (input domain.Input, redirects bool) {
	if r.N != nil && r.N.Value != standardIn {
		return domain.Input{}, false
	}
	switch r.Op {
	case syntax.Hdoc, syntax.DashHdoc:
		return domain.Input{Given: true, Text: w.readable(r.Hdoc)}, true
	case syntax.WordHdoc:
		return domain.Input{Given: true, Text: w.readable(r.Word)}, true
	case syntax.RdrIn, syntax.RdrInOut, syntax.DplIn:
		return domain.Input{Given: true}, true
	}
	return domain.Input{}, false
}

func (w *walker) keepsInput(r *syntax.Redirect) bool {
	if r.Word == nil {
		return false
	}
	from := w.value(r.Word)
	switch r.Op {
	case syntax.RdrIn, syntax.RdrInOut:
		return slices.Contains(ownInputs, from)
	case syntax.DplIn:
		return from == standardIn
	}
	return false
}

func (w *walker) mayKeepInput(r *syntax.Redirect) bool {
	if r.Word == nil || r.Hdoc != nil || r.Op == syntax.WordHdoc {
		return false
	}
	from := w.value(r.Word)
	path := domain.FoldName(filepath.Clean(from))
	return domain.Unread(from) || contain.Within("/dev", path) || contain.Within("/proc", path)
}

func (w *walker) readable(word *syntax.Word) string {
	if word == nil {
		return ""
	}
	return knownText(w.value(word))
}

func (w *walker) call(c *syntax.CallExpr, stdin domain.Input) {
	if len(c.Args) == 0 {
		return
	}
	words := make([]string, len(c.Args))
	for i, arg := range c.Args {
		words[i] = w.value(arg)
	}
	own := shellWords(words)
	w.calls = append(w.calls, domain.Call{
		Words: words, Depth: w.depth, Stdin: stdin, Args: w.script.Args, Replaced: w.script.Replaced, Functions: w.functions,
		Read: own[0] == "eval" || own[0] == "trap",
	})
	w.evaluates = w.evaluates || slices.Contains(takesSubscripts, own[0]) && (own[0] == "let" || slices.ContainsFunc(own[1:], subscriptedName.MatchString))
	w.runsHere(own, stdin)
}

func shellWords(words []string) []string {
	for len(words) > 1 && slices.Contains(inShell, domain.ProgramKey(words[0])) {
		rest := words[1:]
		for len(rest) > 1 && (rest[0] == "-p" || rest[0] == "--") {
			rest = rest[1:]
		}
		if len(rest[0]) > 1 && rest[0][0] == '-' {
			return words
		}
		words = rest
	}
	return words
}

func (w *walker) runsHere(words []string, stdin domain.Input) {
	name := words[0]
	for _, text := range w.aliases[name] {
		w.visit(text, spelled(text, words[1:]), stdin)
	}
	for _, body := range w.functions.Named(name) {
		w.visit(body, body, stdin)
	}
	switch name {
	case "eval":
		w.nested(spelled("", words[1:]), stdin)
	case "trap":
		w.nested(domain.Spelled(domain.ReadTrap(words)), stdin)
	case "alias":
		for _, word := range words[1:] {
			if alias, text, ok := strings.Cut(domain.Spelled(word), "="); ok {
				w.define(w.aliases, alias, text)
			}
		}
	}
}

func (w *walker) define(known map[string][]string, name, text string) {
	size := 1 + len(text)/bytesPerStep
	if w.effort.Spend(size+size*len(known[name])) && !slices.Contains(known[name], text) {
		known[name] = append(known[name], text)
		w.learned = true
	}
}

func (w *walker) visit(learned, text string, stdin domain.Input) {
	key := visit{text: text, stdin: stdin}
	if !w.effort.Spend(1+len(text)/bytesPerStep) || w.running[learned] || w.visited[key] {
		return
	}
	w.running[learned], w.visited[key] = true, true
	w.within(text, stdin)
	w.running[learned] = false
}

func (w *walker) nested(text string, stdin domain.Input) {
	if w.depth == domain.MaxShellDepth {
		w.tooDeep = true
		return
	}
	w.depth++
	w.within(text, stdin)
	w.depth--
}

func (w *walker) within(text string, stdin domain.Input) {
	if !w.effort.Spend(1 + len(text)/bytesPerStep) {
		return
	}
	file, err := parse(text)
	if err != nil {
		w.garbled = true
		text, file = readPieces(w.effort, text)
	}
	if file == nil {
		return
	}
	outer := w.text
	w.text = text
	w.walk(file, stdin)
	w.text = outer
}

func spelled(first string, words []string) string {
	var out []string
	if first != "" {
		out = append(out, first)
	}
	for _, word := range words {
		out = append(out, domain.Spelled(word))
	}
	return strings.Join(out, " ")
}
