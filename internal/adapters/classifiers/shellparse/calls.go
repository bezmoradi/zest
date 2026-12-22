package shellparse

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	homeVariable = "HOME"
	maxFolders   = 64
	maxPasses    = 8
	anyOpenFile  = "{"
	standardIn   = "0"
)

var folderChanges = []string{"cd", "pushd", "popd"}

type function struct {
	text string
	body *syntax.Stmt
}

type visit struct {
	name    string
	stdin   domain.Input
	afterCd bool
}

type statement struct {
	stmt  *syntax.Stmt
	stdin domain.Origin
}

type walker struct {
	script    domain.Script
	text      string
	root      string
	home      string
	homeSet   bool
	homeKnown bool
	afterCd   bool
	calls     []domain.Call
	writes    []domain.Write
	folders   []string
	traps     []string
	current   statement
	nesting   int

	values    map[string]domain.Origin
	learned   bool
	functions map[string]function
	visited   map[visit]bool
	printed   map[string]domain.Origin

	tooManyFolders bool
}

func newWalker(script domain.Script, root, home string, homeSet bool) *walker {
	w := &walker{script: script, root: root, home: home, homeSet: homeSet, values: map[string]domain.Origin{}, functions: map[string]function{}}
	maps.Copy(w.values, script.Values)
	return w
}

func (w *walker) walk(file *syntax.File) bool {
	for range maxPasses {
		w.learned = false
		w.pass(file)
		if w.tooManyFolders {
			break
		}
		if !w.learned {
			return true
		}
	}
	return false
}

func (w *walker) pass(file *syntax.File) {
	w.text, w.homeKnown, w.afterCd, w.folders = w.script.Text, w.homeSet, w.script.AfterCd, slices.Clone(w.script.Folders)
	w.calls, w.writes, w.traps = nil, nil, nil
	w.visited, w.printed = map[visit]bool{}, map[string]domain.Origin{}
	w.stmts(file.Stmts, w.script.Stdin)
	for i := 0; i < len(w.traps); i++ {
		w.runText(w.traps[i], w.script.Stdin)
	}
	for i := range w.calls {
		w.calls[i].Folders = w.folders
	}
}

func (w *walker) learn(name string, origin domain.Origin) {
	if known := w.values[name]; origin.Kind > known.Kind {
		w.values[name] = origin
		w.learned = true
	}
}

func (w *walker) within(text string, read func(file *syntax.File)) {
	if w.nesting == domain.MaxShellDepth || strings.Contains(text, domain.UnreadWord("")) {
		return
	}
	file, err := parse(text)
	if err != nil {
		return
	}
	outer := w.text
	w.text = text
	w.nesting++
	read(file)
	w.nesting--
	w.text = outer
}

func (w *walker) runText(text string, stdin domain.Origin) {
	w.within(text, func(file *syntax.File) { w.stmts(file.Stmts, stdin) })
}

func (w *walker) stmts(list []*syntax.Stmt, stdin domain.Origin) {
	for _, s := range list {
		w.stmt(s, stdin)
	}
}

func (w *walker) stmt(s *syntax.Stmt, stdin domain.Origin) {
	if s == nil {
		return
	}
	outer := w.current
	w.current = statement{stmt: s, stdin: stdin}
	for _, r := range s.Redirs {
		w.substitutions(r)
		if writesFile(r) {
			w.writes = append(w.writes, domain.Write{Path: w.value(r.Word), AfterCd: w.afterCd})
		}
		input, redirects := w.redirected(r, stdin)
		switch {
		case !redirects:
		case r.N == nil || r.N.Value == standardIn:
			stdin = input
			if w.replacesShell(s.Cmd) {
				w.learn(domain.OpenFile(standardIn), input)
			}
		case strings.HasPrefix(r.N.Value, anyOpenFile):
			w.learn(domain.OpenFile(anyOpenFile), input)
		default:
			w.learn(domain.OpenFile(r.N.Value), input)
		}
	}
	w.command(s.Cmd, stdin)
	w.current = outer
}

func (w *walker) replacesShell(cmd syntax.Command) bool {
	call, ok := cmd.(*syntax.CallExpr)
	return ok && len(call.Args) == 1 && w.value(call.Args[0]) == "exec"
}

func (w *walker) redirected(r *syntax.Redirect, stdin domain.Origin) (domain.Origin, bool) {
	switch r.Op {
	case syntax.Hdoc, syntax.DashHdoc:
		return w.inline(r.Hdoc), true
	case syntax.WordHdoc:
		return w.inline(r.Word), true
	case syntax.RdrIn:
		if fromProcess(r.Word) {
			return domain.Origin{Kind: w.origin(r.Word).Kind}, true
		}
		if number, ok := strings.CutPrefix(w.value(r.Word), "/dev/fd/"); ok {
			return w.openFile(number, stdin), true
		}
	case syntax.DplIn:
		if number := w.value(r.Word); number != "-" {
			return w.openFile(number, stdin), true
		}
	}
	return domain.Origin{}, false
}

func (w *walker) openFile(number string, stdin domain.Origin) domain.Origin {
	if number == standardIn {
		return stdin
	}
	out := domain.Origin{Kind: domain.InputHidden}.Or(w.values[domain.OpenFile(anyOpenFile)])
	if !domain.Unread(number) {
		return out.Or(w.values[domain.OpenFile(number)])
	}
	for name, origin := range w.values {
		if domain.IsOpenFile(name) {
			out = out.Or(origin)
		}
	}
	return out
}

func (w *walker) inline(text *syntax.Word) domain.Origin {
	out := domain.Origin{Kind: domain.InputShown}
	if text != nil {
		out.Kind = max(out.Kind, w.origin(text).Kind)
	}
	return out
}

func (w *walker) origin(node syntax.Node) domain.Origin {
	var out domain.Origin
	syntax.Walk(node, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst:
			out = out.Or(domain.Origin{Kind: domain.InputHidden})
			if !w.printsFile(x) {
				out = out.Or(w.input())
			}
		case *syntax.ProcSubst:
			out = out.Or(domain.Origin{Kind: domain.InputHidden})
		case *syntax.Redirect:
			if x.Op == syntax.DplIn || x.Op == syntax.RdrIn && !fromProcess(x.Word) {
				if input, redirects := w.redirected(x, w.input()); redirects {
					out = out.Or(input)
				}
			}
		case *syntax.ParamExp:
			out = out.Or(w.valueOf(x))
		case *syntax.Lit:
			if w.script.HoldsReplaced(x.Value) {
				out = out.Or(w.values[domain.ReplacedValues])
			}
		case *syntax.SglQuoted:
			if w.script.HoldsReplaced(x.Value) {
				out = out.Or(w.values[domain.ReplacedValues])
			}
		case *syntax.CallExpr:
			out = out.Or(w.callOrigin(x))
		}
		return out.Kind != domain.InputDownload
	})
	return out
}

func (w *walker) input() domain.Origin {
	return w.current.stdin.Or(w.values[domain.OpenFile(standardIn)])
}

func (w *walker) printsFile(c *syntax.CmdSubst) bool {
	if len(c.Stmts) != 1 || len(c.Stmts[0].Redirs) > 0 {
		return false
	}
	call, ok := c.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok {
		return false
	}
	words := w.words(call)
	return len(words) > 1 && words[0] == "cat" && !slices.ContainsFunc(words[1:], func(a string) bool {
		return strings.HasPrefix(a, "-") || strings.HasPrefix(a, "/dev/")
	})
}

func (w *walker) valueOf(p *syntax.ParamExp) domain.Origin {
	if p.Excl {
		var out domain.Origin
		for _, origin := range w.values {
			out = out.Or(origin)
		}
		return out
	}
	if p.Param == nil {
		return domain.Origin{}
	}
	return w.values[valueName(p.Param.Value)]
}

func valueName(name string) string {
	if name == "*" || strings.Trim(name, "0123456789") == "" {
		return domain.PositionalValues
	}
	return name
}

func (w *walker) callOrigin(c *syntax.CallExpr) domain.Origin {
	if len(c.Args) == 0 {
		return domain.Origin{}
	}
	reached := domain.Reach(domain.Call{Words: w.words(c)})
	if name, ok := domain.Downloader(reached.Commands); ok {
		return domain.Origin{Kind: domain.InputDownload, By: name}
	}
	var out domain.Origin
	for _, command := range reached.Commands {
		out = out.Or(w.functionOrigin(command.Words[0]))
	}
	for _, script := range reached.Scripts {
		w.within(script.Text, func(file *syntax.File) { out = out.Or(w.origin(file)) })
	}
	return out
}

func (w *walker) functionOrigin(name string) domain.Origin {
	f, ok := w.functions[name]
	if !ok {
		return domain.Origin{}
	}
	if known, read := w.printed[name]; read {
		return known
	}
	w.printed[name] = domain.Origin{}
	outer := w.text
	w.text = f.text
	w.printed[name] = w.origin(f.body)
	w.text = outer
	return w.printed[name]
}

func fromProcess(word *syntax.Word) bool {
	return word != nil && slices.ContainsFunc(word.Parts, func(part syntax.WordPart) bool {
		_, ok := part.(*syntax.ProcSubst)
		return ok
	})
}

func (w *walker) command(cmd syntax.Command, stdin domain.Origin) {
	switch c := cmd.(type) {
	case nil:
	case *syntax.CallExpr:
		w.call(c, stdin)
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			for _, stage := range stages(c) {
				w.stmt(stage, stdin)
				stdin = w.piped(stage, stdin)
			}
			return
		}
		w.stmt(c.X, stdin)
		w.stmt(c.Y, stdin)
	case *syntax.Block:
		w.stmts(c.Stmts, stdin)
	case *syntax.Subshell:
		w.stmts(c.Stmts, stdin)
	case *syntax.IfClause:
		for clause := c; clause != nil; clause = clause.Else {
			w.stmts(clause.Cond, stdin)
			w.stmts(clause.Then, stdin)
		}
	case *syntax.WhileClause:
		w.repeats(c)
		w.stmts(c.Cond, stdin)
		w.stmts(c.Do, stdin)
	case *syntax.ForClause:
		w.substitutions(c.Loop)
		w.loopValue(c.Loop)
		w.repeats(c)
		w.stmts(c.Do, stdin)
	case *syntax.CaseClause:
		w.substitutions(c.Word)
		for _, item := range c.Items {
			for _, pattern := range item.Patterns {
				w.substitutions(pattern)
			}
			w.stmts(item.Stmts, stdin)
		}
	case *syntax.FuncDecl:
		if c.Name != nil {
			w.functions[c.Name.Value] = function{text: w.text, body: c.Body}
		}
		w.stmt(c.Body, stdin)
	case *syntax.TimeClause:
		w.stmt(c.Stmt, stdin)
	case *syntax.CoprocClause:
		w.learn(domain.OpenFile(anyOpenFile), w.piped(c.Stmt, stdin))
		w.stmt(c.Stmt, stdin)
	case *syntax.DeclClause:
		for _, a := range append(c.Assigns, c.Args...) {
			w.assign(a)
		}
	default:
		w.substitutions(c)
	}
}

func (w *walker) loopValue(loop syntax.Loop) {
	words, ok := loop.(*syntax.WordIter)
	if !ok || words.Name == nil {
		return
	}
	if !words.InPos.IsValid() {
		w.learn(words.Name.Value, w.values[domain.PositionalValues])
		return
	}
	for _, item := range words.Items {
		w.learn(words.Name.Value, w.origin(item))
	}
}

func (w *walker) repeats(loop syntax.Node) {
	syntax.Walk(loop, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Subshell, *syntax.CmdSubst, *syntax.ProcSubst:
			return false
		case *syntax.CallExpr:
			if len(x.Args) == 0 {
				return true
			}
			words := shellWords(w.words(x))
			w.afterCd = w.afterCd || changesFolder(words)
			if words[0] == "eval" {
				w.within(strings.Join(words[1:], " "), func(file *syntax.File) { w.repeats(file) })
			}
		}
		return true
	})
}

func stages(b *syntax.BinaryCmd) []*syntax.Stmt {
	var out []*syntax.Stmt
	for _, side := range []*syntax.Stmt{b.X, b.Y} {
		if inner, ok := side.Cmd.(*syntax.BinaryCmd); ok && len(side.Redirs) == 0 && (inner.Op == syntax.Pipe || inner.Op == syntax.PipeAll) {
			out = append(out, stages(inner)...)
			continue
		}
		out = append(out, side)
	}
	return out
}

func (w *walker) piped(stage *syntax.Stmt, stdin domain.Origin) domain.Origin {
	if w.copiesInline(stage) {
		return domain.Origin{Kind: domain.InputShown}
	}
	return domain.Origin{Kind: domain.InputHidden}.Or(stdin).Or(w.origin(stage))
}

func (w *walker) copiesInline(stage *syntax.Stmt) bool {
	call, ok := stage.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) > 0 || len(stage.Redirs) != 1 {
		return false
	}
	words := w.words(call)
	if _, replaced := w.functions["cat"]; replaced {
		return false
	}
	if len(words) == 0 || words[0] != "cat" || len(words) > 2 || len(words) == 2 && words[1] != "-" {
		return false
	}
	r := stage.Redirs[0]
	input, redirects := w.redirected(r, domain.Origin{})
	return redirects && r.N == nil && input.Kind == domain.InputShown
}

func (w *walker) assign(a *syntax.Assign) {
	w.substitutions(a)
	if a.Name == nil {
		return
	}
	if a.Name.Value == homeVariable {
		w.homeKnown = false
	}
	if !a.Naked {
		w.learn(a.Name.Value, w.origin(a))
	}
}

func (w *walker) words(c *syntax.CallExpr) []string {
	words := make([]string, len(c.Args))
	for i, arg := range c.Args {
		words[i] = w.value(arg)
	}
	return words
}

func (w *walker) call(c *syntax.CallExpr, stdin domain.Origin) {
	for _, a := range c.Assigns {
		w.assign(a)
	}
	for _, arg := range c.Args {
		w.substitutions(arg)
	}
	if len(c.Args) == 0 {
		return
	}
	stdin = stdin.Or(w.values[domain.OpenFile(standardIn)])
	words := w.words(c)
	origins := make([]domain.Origin, len(words))
	var downloaded []string
	for i, arg := range c.Args {
		origins[i] = w.origin(arg)
		if origins[i].Kind == domain.InputDownload {
			downloaded = append(downloaded, words[i])
		}
	}
	call := domain.Call{
		AfterCd:    w.afterCd,
		Stdin:      stdin,
		Values:     w.values,
		Replaced:   w.script.Replaced,
		Words:      words,
		Downloaded: downloaded,
	}
	w.calls = append(w.calls, call)
	for _, folder := range domain.FoldersEntered(call) {
		w.enter(folder)
	}
	own := shellWords(words)
	w.runsHere(own, origins[len(words)-len(own):], stdin)
}

func shellWords(words []string) []string {
	for len(words) > 1 && slices.Contains([]string{"builtin", "command"}, domain.ProgramKey(words[0])) {
		words = words[1:]
	}
	return words
}

func (w *walker) runsHere(words []string, origins []domain.Origin, stdin domain.Origin) {
	name := words[0]
	if f, ok := w.functions[name]; ok {
		w.learn(domain.PositionalValues, highest(origins[1:]))
		if v := (visit{name: name, stdin: stdin.Kind, afterCd: w.afterCd}); !w.visited[v] {
			w.visited[v] = true
			outer := w.text
			w.text = f.text
			w.stmt(f.body, stdin)
			w.text = outer
		}
		return
	}
	switch name {
	case "eval":
		w.runText(strings.Join(words[1:], " "), stdin)
	case "trap":
		if text := domain.TrapText(words); text != "" && !slices.Contains(w.traps, text) {
			w.traps = append(w.traps, text)
		}
	case "set":
		w.learn(domain.PositionalValues, highest(origins[1:]))
	case "read":
		w.reads(words[1:], "dinNptu", "REPLY", stdin)
	case "mapfile", "readarray":
		w.reads(words[1:], "dnOsucC", "MAPFILE", stdin)
	case "printf":
		if target, ok := printfTarget(words); ok {
			w.learn(target, highest(origins))
		}
	}
	if changesFolder(words) {
		w.changeFolder(words)
	}
}

func highest(origins []domain.Origin) domain.Origin {
	var out domain.Origin
	for _, origin := range origins {
		out = out.Or(origin)
	}
	return out
}

func printfTarget(words []string) (string, bool) {
	if len(words) < 2 || !strings.HasPrefix(words[1], "-v") {
		return "", false
	}
	if target := words[1][2:]; target != "" {
		return arrayName(target), true
	}
	if len(words) < 3 {
		return "", false
	}
	return arrayName(words[2]), true
}

func arrayName(target string) string {
	name, _, _ := strings.Cut(target, "[")
	return name
}

func (w *walker) reads(args []string, takesValue, defaultName string, stdin domain.Origin) {
	var names []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") || len(args[i]) == 1 {
			names = append(names, arrayName(args[i]))
			continue
		}
		letters := args[i][1:]
		at := strings.IndexAny(letters, takesValue)
		if at < 0 {
			continue
		}
		value := letters[at+1:]
		if value == "" && i+1 < len(args) {
			i++
			value = args[i]
		}
		if letters[at] == 'u' {
			stdin = w.openFile(value, stdin)
		}
	}
	if len(names) == 0 {
		names = []string{defaultName}
	}
	if stdin.Kind == domain.InputNone {
		stdin.Kind = domain.InputHidden
	}
	for _, name := range names {
		w.learn(name, stdin)
	}
}

func changesFolder(words []string) bool {
	return slices.Contains(folderChanges, domain.ProgramKey(domain.Written(words[0])))
}

func (w *walker) changeFolder(words []string) {
	w.afterCd = true
	if domain.ProgramKey(domain.Written(words[0])) == "popd" {
		return
	}
	target := ""
	for _, word := range words[1:] {
		if !strings.HasPrefix(word, "-") || word == "-" {
			target = word
			break
		}
	}
	if target == "" && w.homeKnown {
		target = w.home
	}
	if target != "-" {
		w.enter(target)
	}
}

func (w *walker) enter(target string) {
	if target == "" || domain.Unread(target) {
		return
	}
	bases := []string{""}
	if !filepath.IsAbs(target) {
		bases = append([]string{w.root}, w.folders...)
	}
	for _, base := range bases {
		if folder := filepath.Join(base, target); !slices.Contains(w.folders, folder) {
			w.folders = append(w.folders, folder)
		}
	}
	w.tooManyFolders = w.tooManyFolders || len(w.folders) > maxFolders
}

func (w *walker) substitutions(node syntax.Node) {
	if node == nil {
		return
	}
	syntax.Walk(node, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst:
			w.stmts(x.Stmts, w.input())
			return false
		case *syntax.ProcSubst:
			var stdin domain.Origin
			if x.Op == syntax.CmdOut {
				stdin = domain.Origin{Kind: domain.InputHidden}.Or(w.current.stdin)
				if w.current.stmt != nil {
					stdin = stdin.Or(w.origin(w.current.stmt))
				}
			}
			w.stmts(x.Stmts, stdin)
			return false
		case *syntax.ParamExp:
			if x.Param != nil && x.Exp != nil && x.Exp.Word != nil && (x.Exp.Op == syntax.AssignUnset || x.Exp.Op == syntax.AssignUnsetOrNull) {
				w.learn(x.Param.Value, w.origin(x.Exp.Word))
			}
		}
		return true
	})
}

func (w *walker) value(word *syntax.Word) string {
	text := w.expanded(word)
	if !domain.Unread(text) && w.script.HoldsReplaced(text) {
		return domain.UnreadWord(text)
	}
	return text
}

func (w *walker) expanded(word *syntax.Word) string {
	var b strings.Builder
	for i, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if braceExpands(p.Value) {
				return w.unread(word)
			}
			text := unescape(p.Value, false)
			if i == 0 && strings.HasPrefix(p.Value, "~") {
				rest := text[1:]
				if !w.homeKnown || rest != "" && !strings.HasPrefix(rest, "/") {
					return w.unread(word)
				}
				text = w.home + rest
			}
			if i == 0 {
				expanded, ok := w.assignmentTildes(p.Value, text, len(word.Parts) == 1)
				if !ok {
					return w.unread(word)
				}
				text = expanded
			}
			b.WriteString(text)
		case *syntax.SglQuoted:
			if p.Dollar {
				return w.unread(word)
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			if p.Dollar {
				return w.unread(word)
			}
			for _, inner := range p.Parts {
				switch q := inner.(type) {
				case *syntax.Lit:
					b.WriteString(unescape(q.Value, true))
				case *syntax.ParamExp:
					if !w.homeParam(q) {
						return w.unread(word)
					}
					b.WriteString(w.home)
				default:
					return w.unread(word)
				}
			}
		case *syntax.ParamExp:
			if !w.homeParam(p) {
				return w.unread(word)
			}
			b.WriteString(w.home)
		default:
			return w.unread(word)
		}
	}
	return b.String()
}

func (w *walker) assignmentTildes(raw, text string, whole bool) (string, bool) {
	name, value, ok := strings.Cut(raw, "=")
	if !ok || !shellName(name) || !strings.Contains(value, "~") {
		return text, true
	}
	if strings.Contains(raw, `\`) {
		return "", false
	}
	segments := strings.Split(value, ":")
	for k, segment := range segments {
		prefix, rest, slash := strings.Cut(segment, "/")
		if !strings.HasPrefix(prefix, "~") {
			continue
		}
		last := k == len(segments)-1
		if prefix != "~" || !w.homeKnown || last && !slash && !whole {
			return "", false
		}
		segments[k] = w.home
		if slash {
			segments[k] += "/" + rest
		}
	}
	return name + "=" + strings.Join(segments, ":"), true
}

func shellName(name string) bool {
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	})
}

func (w *walker) homeParam(p *syntax.ParamExp) bool {
	written := w.written(p)
	return w.homeKnown && (written == "$"+homeVariable || written == "${"+homeVariable+"}")
}

func braceExpands(lit string) bool {
	open := strings.IndexByte(lit, '{')
	if open < 0 {
		return false
	}
	inner := lit[open:]
	return strings.Contains(inner, "}") && (strings.Contains(inner, ",") || strings.Contains(inner, ".."))
}

func (w *walker) unread(word *syntax.Word) string {
	return domain.UnreadWord(w.written(word))
}

func (w *walker) written(node syntax.Node) string {
	start, end := int(node.Pos().Offset()), int(node.End().Offset())
	if start < 0 || end > len(w.text) || start >= end {
		return ""
	}
	return w.text[start:end]
}
