package shellparse

import (
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	exportCommand   = "export"
	localCommand    = "local"
	readonlyCommand = "readonly"
	coprocDefault   = "COPROC"
	homeVariable    = "HOME"
	workingFolder   = "PWD"
	temporaryFolder = "TMPDIR"
	fieldSeparators = "IFS"
	usualSeparators = " \t\n"
	anyOpenFile     = "{"
	standardIn      = "0"
	anyPattern      = "*"
	bytesPerStep    = 8
	trapsPerStep    = 32
	takersPerStep   = 32

	echoFlags     = "neE"
	readFileName  = "file"
	readsArray    = 'a'
	scriptSuffix  = ".py"
	maxShownInput = 4096
)

var (
	folderChanges     = []string{"cd", "pushd", "popd"}
	keepsVariable     = []string{exportCommand, readonlyCommand}
	inShell           = []string{"builtin", "command", "noglob", "nocorrect", "-"}
	arithmeticAssigns = []syntax.BinAritOperator{
		syntax.Assgn, syntax.AddAssgn, syntax.SubAssgn, syntax.MulAssgn, syntax.QuoAssgn, syntax.RemAssgn, syntax.AndAssgn, syntax.OrAssgn, syntax.XorAssgn, syntax.ShlAssgn, syntax.ShrAssgn,
	}
	subscriptedName = regexp.MustCompile(`^(?:-v)?[A-Za-z_]\w*\[`)
	computedNames   = regexp.MustCompile(`(?:\+\+|--)\s*([A-Za-z_]\w*)|([A-Za-z_]\w*)(?:\[[^\]=]*\])?\s*(?:\+\+|--|(?:<<|>>|[-+*/%&^|])?=)`)
	numberTests     = []syntax.BinTestOperator{syntax.TsEql, syntax.TsNeq, syntax.TsLeq, syntax.TsGeq, syntax.TsLss, syntax.TsGtr}
	takesSubscripts = slices.Concat(evaluators, namesVariable, []string{waitCommand})
	printers        = []string{"echo", "printf"}
	printfBreaks    = strings.NewReplacer(`\n`, "\n", `\0`, "\n", `\t`, "\t")
)

type visit struct {
	text     string
	stdin    domain.Origin
	place    string
	certain  string
	given    *domain.Given
	captured bool
}

type trap struct {
	text       string
	onlyAtExit bool
	certain    string
}

type departure struct {
	place domain.Place
	traps []trap
	given *domain.Given
}

type statement struct {
	stmt  *syntax.Stmt
	stdin domain.Origin
}

type unreadLines struct {
	rest  string
	known bool
}

type feeding struct {
	stage *syntax.Stmt
	from  [][]string
	alone bool
}

type printing struct {
	node  syntax.Node
	stdin domain.Origin
}

type walker struct {
	effort     *domain.Effort
	script     domain.Script
	root       string
	text       string
	home       string
	homeSet    bool
	homeKnown  bool
	calls      []domain.Call
	writes     []domain.Write
	inputs     []domain.Write
	sources    []string
	holdsText  bool
	evaluating bool
	heldBack   bool
	captured   bool
	realPath   func(path string) (string, bool)
	traps      []trap
	current    statement
	lines      unreadLines
	fed        feeding
	feed       [][]string
	listed     []domain.Listed
	depth      int
	tooDeep    bool
	garbled    bool

	place       domain.Place
	settled     bool
	steps       int
	keepsTraps  bool
	globs       domain.GlobSettings
	lastStaysIn bool

	values    *domain.Values
	learned   bool
	takers    map[string][]string
	looped    map[string]bool
	scripts   map[string]bool
	refed     bool
	changed   map[string]bool
	calling   int
	inBody    int
	functions *domain.Definitions
	aliases   *domain.Definitions
	unused    map[*syntax.FuncDecl]bool

	temps      map[string]tempSetting
	wholeTemps bool
	temporary  string
	plain      map[string]plainSetting
	sought     map[string]bool
	passes     int
	bare       string
	readsTemp  bool
	spoiled    map[string]bool
	filled     map[string]bool
	certain    string
	onSuccess  string
	links      bool
	entered    map[string]bool
	locals     map[string]bool
	pins       string

	given   *domain.Given
	ways    int
	valued  bool
	named   domain.GivenNames
	splits  bool
	running map[string]bool
	scoped  []string

	readOnly   map[string]bool
	oneSetting map[string]bool

	files     map[string]parsedText
	visited   map[visit]departure
	printed   map[printing]domain.Origin
	bodies    map[visit]domain.Origin
	readers   map[*syntax.CmdSubst]bool
	expanding map[string]bool
	reading   map[string]bool
}

func newWalker(effort *domain.Effort, script domain.Script, root, home string, homeSet bool) *walker {
	return &walker{
		effort: effort, script: script, root: root, home: home, homeSet: homeSet, values: script.Values.Over(), takers: map[string][]string{}, changed: map[string]bool{},
		temps: map[string]tempSetting{}, plain: map[string]plainSetting{}, sought: map[string]bool{}, spoiled: map[string]bool{}, filled: map[string]bool{}, locals: map[string]bool{}, named: domain.GivenNames{}, readOnly: map[string]bool{}, oneSetting: map[string]bool{},
		keepsTraps: script.KeepsTraps, globs: script.Globs, listed: slices.Clone(script.Listed), functions: script.Functions.Over(), aliases: (*domain.Definitions)(nil).Over(), files: map[string]parsedText{},
	}
}

func (w *walker) walk(file *syntax.File) {
	if w.script.Functions == nil {
		w.unused = w.replacedUnused(file, w.script.Text)
	}
	w.text = w.script.Text
	w.bare = quotesOut.Replace(w.text)
	w.seeks(file)
	for w.learned = true; w.learned && !w.effort.Spent(); {
		w.passes++
		w.learned = false
		w.pass(file)
		if w.evaluating && w.heldBack {
			w.learned, w.heldBack = true, false
		}
	}
}

func (w *walker) replacedUnused(file *syntax.File, text string) map[*syntax.FuncDecl]bool {
	out, last := map[*syntax.FuncDecl]bool{}, map[string]*syntax.FuncDecl{}
	for _, s := range file.Stmts {
		f, ok := s.Cmd.(*syntax.FuncDecl)
		if !ok || f.Name == nil || s.Background || s.Coprocess {
			continue
		}
		name := f.Name.Value
		first, seen := last[name]
		if !seen {
			last[name] = f
			continue
		}
		if first != nil && w.effort.Spend(1+int(f.Pos().Offset())/bytesPerStep) && strings.Count(text[:f.Name.Pos().Offset()], name) == 1 {
			out[first] = true
		}
		last[name] = nil
	}
	return out
}

func (w *walker) pass(file *syntax.File) {
	w.text, w.homeKnown, w.place, w.depth, w.lastStaysIn = w.script.Text, w.homeSet, w.script.Place, w.script.Depth, w.script.LastStaysIn
	w.calls, w.writes, w.certain, w.onSuccess, w.entered = nil, nil, "", "", map[string]bool{}
	w.inputs, w.sources, w.captured = nil, nil, w.script.Captured
	w.given, w.running, w.scoped, w.lines = w.script.Given, map[string]bool{}, nil, linesIn(w.script.Stdin)
	if w.script.WrittenOut && !w.place.AfterCd {
		w.given = w.given.With(workingFolder, []string{w.root})
	}
	w.visited, w.expanding, w.reading = map[visit]departure{}, map[string]bool{}, map[string]bool{}
	w.printed, w.bodies, w.readers = map[printing]domain.Origin{}, map[visit]domain.Origin{}, map[*syntax.CmdSubst]bool{}
	w.apart(func() { w.stmts(file.Stmts, w.script.Stdin) })
}

func (w *walker) apart(read func()) {
	place, traps, settled, certain, entered, given := w.place, w.traps, w.settled, w.certain, w.entered, w.given
	w.settled = false
	w.traps = slices.DeleteFunc(slices.Clone(traps), func(t trap) bool { return t.onlyAtExit || !w.keepsTraps })
	read()
	for i := 0; i < len(w.traps); i++ {
		w.certain = w.traps[i].certain
		w.nested(w.traps[i].text, func(file *syntax.File) { w.stmts(file.Stmts, w.script.Stdin) })
	}
	w.place, w.traps, w.settled, w.entered, w.given = place, traps, settled, entered, given
	w.keepCertain(certain)
}

func (w *walker) round(read func()) {
	start, traps, steps := w.place.Key(), len(w.traps), w.steps
	read()
	if w.settled || w.place.Key() == start && len(w.traps) == traps {
		return
	}
	w.settled = true
	w.place.Astray = w.place.Astray || w.steps != steps
	read()
	w.settled = false
}

func (w *walker) learn(name string, origin domain.Origin) {
	if known := w.values.Of(name); origin.Kind > known.Kind {
		w.values.Hold(name, origin)
		w.learned = true
		for _, other := range w.takers[name] {
			w.learn(other, origin)
		}
	}
}

func (w *walker) refers(name, target string) {
	w.sets(target)
	w.forgets(name)
	w.changes(name)
	w.changes(target)
	w.change(target)
	w.takes(name, target)
	w.takes(target, name)
	w.learn(name, w.values.Of(target))
	w.learn(target, w.values.Of(name))
}

func (w *walker) takes(name, from string) {
	if name != from && w.effort.Spend(1+len(w.takers[from])/takersPerStep) && !slices.Contains(w.takers[from], name) {
		w.takers[from] = append(w.takers[from], name)
		w.learned = w.learned || len(w.temps)+len(w.listed) > 0
	}
}

func (w *walker) takesArguments(words []string) {
	for _, word := range words {
		for _, from := range domain.NamedVariables(word) {
			w.takes(domain.PositionalValues, valueName(from))
		}
	}
}

func (w *walker) takesValues(name string, value syntax.Node) {
	syntax.Walk(value, func(n syntax.Node) bool {
		if p, ok := n.(*syntax.ParamExp); ok && p.Param != nil && !p.Excl {
			w.takes(name, valueName(p.Param.Value))
		}
		return w.effort.Spend(1)
	})
}

func (w *walker) changes(name string) {
	if (w.looped != nil || w.calling > 0 || w.scripts[name]) && !w.changed[name] {
		w.changed[name], w.learned = true, true
	}
}

func (w *walker) changeTo(name string, origin domain.Origin) {
	w.change(name)
	w.changes(name)
	w.expandWith(domain.GlobSettingsFrom(name))
	w.learn(name, origin)
}

type parsedText struct {
	text string
	file *syntax.File
}

func (w *walker) parse(text string) parsedText {
	parsed, known := w.files[text]
	if !known && w.effort.Spend(1+len(text)/bytesPerStep) {
		parsed.text = text
		var err error
		if parsed.file, err = parse(text); err != nil {
			w.garbled = true
			parsed.text, parsed.file = readPieces(w.effort, text)
		}
		w.files[text] = parsed
	}
	return parsed
}

func (w *walker) within(text string, read func(file *syntax.File)) {
	parsed := w.parse(text)
	if parsed.file == nil {
		return
	}
	outer := w.text
	w.text = parsed.text
	read(parsed.file)
	w.text = outer
}

func (w *walker) nested(text string, read func(file *syntax.File)) {
	if w.depth == domain.MaxShellDepth {
		w.tooDeep = true
		return
	}
	w.depth++
	w.within(text, read)
	w.depth--
}

func (w *walker) maybe(read func()) {
	certain := w.certain
	read()
	w.keepCertain(certain)
}

func (w *walker) stmts(list []*syntax.Stmt, stdin domain.Origin) {
	for _, s := range list {
		w.stmt(s, stdin)
	}
}

func (w *walker) stmt(s *syntax.Stmt, stdin domain.Origin) {
	if s == nil || !w.effort.Spend(1) {
		return
	}
	if s.Background || s.Coprocess {
		w.apart(func() { w.inPlace(s, stdin) })
		return
	}
	w.inPlace(s, stdin)
}

func (w *walker) inPlace(s *syntax.Stmt, stdin domain.Origin) {
	outer, refed, feed, lines, ownInput := w.current, w.refed, w.feed, w.lines, false
	w.current = statement{stmt: s, stdin: stdin}
	for _, r := range s.Redirs {
		w.substitutions(r)
		if r.N != nil {
			if name, found := strings.CutPrefix(r.N.Value, "{"); found {
				w.resets(arrayName(strings.TrimSuffix(name, "}")))
			}
		}
		if writesFile(r) {
			w.writes = append(w.writes, domain.Write{Path: w.value(r.Word), Place: w.place, Globs: w.globs, Listed: w.reachable()})
		}
		if r.Op == syntax.RdrIn && !fromProcess(r.Word) {
			w.inputs = append(w.inputs, domain.Write{Path: w.value(r.Word), Place: w.place, Globs: w.globs})
		}
		for _, given := range []*syntax.Word{r.Hdoc, r.Word} {
			if given != nil && slices.Contains(shownInputs, r.Op) && (w.captured || w.takesNames(s)) {
				w.notesSource(given)
			}
		}
		input, redirects := w.redirected(r, stdin)
		if opensInput(r) && (r.N == nil || r.N.Value == standardIn) {
			w.lines, ownInput = linesIn(input), true
		}
		switch {
		case !redirects:
		case r.N == nil || r.N.Value == standardIn:
			stdin, w.refed, w.feed = input, true, w.processStages(r)
			if w.replacesShell(s.Cmd) {
				w.learn(domain.OpenFile(standardIn), input)
			}
		case strings.HasPrefix(r.N.Value, anyOpenFile):
			w.learn(domain.OpenFile(anyOpenFile), input)
		default:
			w.learn(domain.OpenFile(r.N.Value), input)
		}
	}
	certain := w.certain
	w.capturing(w.savesOutput(s), func() { w.command(s.Cmd, stdin) })
	if len(s.Redirs) > 0 {
		w.certain = certain
	}
	if s.Negated {
		w.onSuccess = w.certain
	}
	w.current, w.refed, w.feed = outer, refed, feed
	if ownInput {
		w.lines = lines
	}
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
		if number, ok := strings.CutPrefix(path.Clean(w.value(r.Word)), "/dev/fd/"); ok {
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
	out := domain.Origin{Kind: domain.InputUntold}.Or(w.values.Of(domain.OpenFile(anyOpenFile)))
	if !domain.Unread(number) {
		return out.Or(w.values.Of(domain.OpenFile(number)))
	}
	return out.Or(w.values.Any(w.effort, domain.IsOpenFile))
}

func (w *walker) inline(text *syntax.Word) domain.Origin {
	out := domain.Origin{Kind: domain.InputShown}
	if text != nil {
		out.Kind = max(out.Kind, w.origin(text).Kind)
		out.Text = shownInput(w.value(text))
	}
	return out
}

func (w *walker) origin(node syntax.Node) domain.Origin {
	var out domain.Origin
	syntax.Walk(node, func(n syntax.Node) bool {
		if !w.effort.Spend(1) {
			return false
		}
		switch x := n.(type) {
		case *syntax.CmdSubst:
			out = out.Or(w.output(x, x.Stmts, func() bool { return w.anyReads(x.Stmts) }))
			return false
		case *syntax.ProcSubst:
			out = out.Or(w.output(x, x.Stmts, func() bool { return false }))
			return false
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
				out = out.Or(w.values.Of(domain.ReplacedValues))
			}
		case *syntax.SglQuoted:
			if w.script.HoldsReplaced(x.Value) {
				out = out.Or(w.values.Of(domain.ReplacedValues))
			}
		case *syntax.CallExpr:
			out = out.Or(w.callOrigin(x))
		}
		return out.Kind != domain.InputDownload
	})
	return out
}

func (w *walker) output(node syntax.Node, list []*syntax.Stmt, readsInput func() bool) domain.Origin {
	key := printing{node: node, stdin: w.input()}
	if known, read := w.printed[key]; read {
		return known
	}
	out := domain.Origin{Kind: domain.InputHidden}
	if readsInput() {
		out = out.Or(key.stdin)
	}
	for _, s := range list {
		out = out.Or(w.origin(s))
	}
	w.printed[key] = out
	return out
}

func (w *walker) input() domain.Origin {
	return w.current.stdin.Or(w.values.Of(domain.OpenFile(standardIn)))
}

func (w *walker) valueOf(p *syntax.ParamExp) domain.Origin {
	if p.Excl {
		return w.values.Any(w.effort, func(string) bool { return true })
	}
	if p.Param == nil {
		return domain.Origin{}
	}
	return w.values.Of(valueName(p.Param.Value))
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
	reached := w.reach(c)
	if name, ok := domain.Downloader(reached.Commands); ok {
		return domain.Origin{Kind: domain.InputDownload, By: name}
	}
	var out domain.Origin
	for _, command := range reached.Commands {
		for _, body := range w.bodiesOf(command.Words[0]) {
			out = out.Or(w.bodyOrigin(body))
		}
	}
	for _, script := range reached.Scripts {
		w.nested(script.Text, func(file *syntax.File) { out = out.Or(w.origin(file)) })
	}
	return out
}

func (w *walker) bodiesOf(name string) []string {
	return slices.Concat(w.functions.Of(name), w.aliases.Of(name))
}

func (w *walker) bodyOrigin(body string) domain.Origin {
	key := visit{text: body, stdin: w.input()}
	if known, read := w.bodies[key]; read {
		return known
	}
	w.bodies[key] = domain.Origin{}
	w.within(body, func(file *syntax.File) { w.bodies[key] = w.origin(file) })
	return w.bodies[key]
}

func fromProcess(word *syntax.Word) bool {
	return word != nil && slices.ContainsFunc(word.Parts, func(part syntax.WordPart) bool {
		_, ok := part.(*syntax.ProcSubst)
		return ok
	})
}

func (w *walker) command(cmd syntax.Command, stdin domain.Origin) {
	if both, ok := cmd.(*syntax.BinaryCmd); ok && both.Op != syntax.Pipe && both.Op != syntax.PipeAll {
		w.either(both, stdin)
		return
	}
	w.simple(cmd, stdin)
	if _, ok := cmd.(*syntax.Block); !ok {
		w.onSuccess = w.certain
	}
}

func (w *walker) either(c *syntax.BinaryCmd, stdin domain.Origin) {
	w.stmt(c.X, stdin)
	certain := w.certain
	if c.Op == syntax.AndStmt {
		w.certain = w.onSuccess
	}
	w.sometimes(func() { w.stmt(c.Y, stdin) })
	if c.Op != syntax.AndStmt {
		w.onSuccess = certain
	}
	w.certain = certain
}

func (w *walker) simple(cmd syntax.Command, stdin domain.Origin) {
	switch c := cmd.(type) {
	case nil:
	case *syntax.CallExpr:
		w.call(c, stdin)
	case *syntax.BinaryCmd:
		w.pipeline(stages(c), !pipesErrors(c), stdin)
	case *syntax.Block:
		w.stmts(c.Stmts, stdin)
	case *syntax.Subshell:
		w.apart(func() { w.stmts(c.Stmts, stdin) })
	case *syntax.IfClause:
		w.stmts(c.Cond, stdin)
		certain, before := w.certain, w.given
		var outs []*domain.Given
		for clause := c; ; w.stmts(clause.Cond, stdin) {
			tested := w.given
			if len(clause.Cond) > 0 {
				w.certain = w.onSuccess
			}
			w.stmts(clause.Then, stdin)
			w.certain = certain
			outs = append(outs, w.given)
			w.given = tested
			if clause.Else == nil && len(clause.Cond) > 0 {
				outs = append(outs, tested)
			}
			if clause = clause.Else; clause == nil {
				break
			}
		}
		w.given = before.Either(w.effort, outs...)
	case *syntax.WhileClause:
		outer, refed := w.looped, w.refed
		w.sometimes(func() {
			w.round(func() {
				w.looped, w.refed = map[string]bool{}, false
				if !refed && w.effort.Spend(1+len(outer)) {
					maps.Copy(w.looped, outer)
				}
				w.maybe(func() {
					w.eachLine(func() {
						w.stmts(c.Cond, stdin)
						w.stmts(c.Do, stdin)
					})
				})
			})
		})
		w.looped, w.refed = outer, refed
	case *syntax.ForClause:
		w.substitutions(c.Loop)
		outer := w.scripts
		w.loopValue(c.Loop)
		w.forEach(c.Loop, func() { w.maybe(func() { w.stmts(c.Do, stdin) }) })
		w.scripts = outer
	case *syntax.CaseClause:
		w.substitutions(c.Word)
		before, always := w.given, false
		var outs []*domain.Given
		for _, item := range c.Items {
			w.given = before
			for _, pattern := range item.Patterns {
				w.substitutions(pattern)
				always = always || pattern.Lit() == anyPattern
			}
			w.maybe(func() { w.stmts(item.Stmts, stdin) })
			outs = append(outs, w.given)
		}
		if !always {
			outs = append(outs, before)
		}
		w.given = before.Either(w.effort, outs...)
	case *syntax.FuncDecl:
		if c.Name != nil && !w.unused[c] {
			w.define(w.functions, c.Name.Value, w.written(c.Body))
		}
		w.inBody++
		w.apart(func() {
			w.certain, w.given = w.everyTemp(), nil
			w.stmt(c.Body, stdin)
		})
		w.inBody--
	case *syntax.TimeClause:
		w.stmt(c.Stmt, stdin)
	case *syntax.CoprocClause:
		w.learn(domain.OpenFile(anyOpenFile), w.piped(c.Stmt, stdin))
		w.resets(coprocName(c))
		w.resets(coprocName(c) + "_PID")
		w.apart(func() { w.stmt(c.Stmt, stdin) })
	case *syntax.DeclClause:
		w.declare(c)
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
		w.takes(words.Name.Value, domain.PositionalValues)
		w.changeTo(words.Name.Value, w.values.Of(domain.PositionalValues))
		return
	}
	for _, item := range words.Items {
		w.expandsHeld(words.Name.Value + "=" + w.value(item))
		w.notesSource(item)
		w.takesValues(words.Name.Value, item)
		w.lists(words.Name.Value, w.foundIn(item))
	}
	if name := words.Name.Value; len(words.Items) > 0 && !slices.ContainsFunc(words.Items, func(item *syntax.Word) bool { return !w.namesScript(item) }) && w.effort.Spend(1+len(w.scripts)) {
		w.scripts = maps.Clone(w.scripts)
		if w.scripts == nil {
			w.scripts = map[string]bool{}
		}
		w.scripts[name] = true
		w.spoil(name)
		for _, item := range words.Items {
			w.learn(name, w.origin(item))
		}
		return
	}
	for _, item := range words.Items {
		w.changeTo(words.Name.Value, w.origin(item))
	}
}

func (w *walker) pipeline(stages []*syntax.Stmt, alone bool, stdin domain.Origin) {
	refed, fed, feed, lines := w.refed, w.fed, w.feed, w.lines
	defer func() { w.refed, w.fed, w.feed, w.lines = refed, fed, feed, lines }()
	lastTaker := len(stages) - 1
	for lastTaker > 0 && !w.takesNames(stages[lastTaker]) {
		lastTaker--
	}
	var from [][]string
	for i, stage := range stages {
		w.fed = feeding{stage: stage, from: from, alone: alone && !slices.ContainsFunc(stage.Redirs, opensInput)}
		w.refed = refed || i > 0
		if i > 0 {
			w.feed, w.lines = from, linesIn(stdin)
		}
		if i == len(stages)-1 && w.lastStaysIn {
			w.maybe(func() { w.stmt(stage, stdin) })
			return
		}
		w.capturing(i < lastTaker, func() { w.apart(func() { w.stmt(stage, stdin) }) })
		stdin = w.piped(stage, stdin)
		alone = alone && w.onlyPrints(stage)
		from = w.printedInto(stage, from)
	}
}

func pipesErrors(c *syntax.BinaryCmd) bool {
	if c.Op == syntax.PipeAll {
		return true
	}
	return slices.ContainsFunc([]*syntax.Stmt{c.X, c.Y}, func(side *syntax.Stmt) bool {
		inner, ok := side.Cmd.(*syntax.BinaryCmd)
		return ok && len(side.Redirs) == 0 && pipesErrors(inner)
	})
}

func opensInput(r *syntax.Redirect) bool {
	switch r.Op {
	case syntax.RdrIn, syntax.RdrInOut, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
		return true
	}
	return false
}

func (w *walker) onlyPrints(stage *syntax.Stmt) bool {
	call, ok := stage.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 || len(call.Assigns) > 0 || slices.ContainsFunc(stage.Redirs, func(r *syntax.Redirect) bool { return !w.hidesErrors(r) }) {
		return false
	}
	return len(w.bodiesOf(w.value(call.Args[0]))) == 0
}

func (w *walker) printedInto(stage *syntax.Stmt, from [][]string) [][]string {
	call, ok := stage.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return nil
	}
	words, args := w.callWords(call.Args)
	if domain.RunsFd(w.effort, words) {
		for i, arg := range args {
			if holdsPattern(arg) && !domain.Unread(words[i]) {
				words[i] = domain.UnreadWord(w.written(arg))
			}
		}
	}
	return append(slices.Clone(from), words)
}

func (w *walker) lists(name string, stages [][]string) {
	found := domain.Listed{Name: name, Stages: stages}
	if len(stages) == 0 || !w.effort.Spend(1+len(w.listed)) || slices.ContainsFunc(w.listed, func(l domain.Listed) bool { return l.Key() == found.Key() }) {
		return
	}
	w.listed, w.learned = append(w.listed, found), true
}

func (w *walker) reachable() []domain.Listed {
	var out []domain.Listed
	for _, from := range w.listed {
		out = append(out, from)
		if from.Text {
			continue
		}
		seen := map[string]bool{from.Name: true}
		for names := []string{from.Name}; len(names) > 0; names = names[1:] {
			for _, taker := range w.takers[names[0]] {
				if seen[taker] || !w.effort.Spend(1) {
					continue
				}
				seen[taker] = true
				names = append(names, taker)
				out = append(out, domain.Listed{Name: taker, Stages: from.Stages})
			}
		}
	}
	return out
}

func (w *walker) processStages(r *syntax.Redirect) [][]string {
	if r.Op != syntax.RdrIn || r.Word == nil || len(r.Word.Parts) != 1 {
		return nil
	}
	from, ok := r.Word.Parts[0].(*syntax.ProcSubst)
	if !ok {
		return nil
	}
	return w.stagesIn(from.Stmts)
}

func (w *walker) stagesIn(list []*syntax.Stmt) [][]string {
	if len(list) != 1 {
		return nil
	}
	all := []*syntax.Stmt{list[0]}
	if both, ok := list[0].Cmd.(*syntax.BinaryCmd); ok && (both.Op == syntax.Pipe || both.Op == syntax.PipeAll) {
		all = stages(both)
	}
	var from [][]string
	for _, stage := range all {
		if from = w.printedInto(stage, from); from == nil {
			return nil
		}
	}
	return from
}

func (w *walker) foundIn(item *syntax.Word) [][]string {
	parts := item.Parts
	if len(parts) == 1 {
		if quoted, ok := parts[0].(*syntax.DblQuoted); ok {
			parts = quoted.Parts
		}
	}
	if len(parts) != 1 {
		return nil
	}
	output, ok := parts[0].(*syntax.CmdSubst)
	if !ok {
		return nil
	}
	return w.stagesIn(output.Stmts)
}

func (w *walker) listsIn(arg *syntax.Word) []domain.Listed {
	stages := w.foundIn(arg)
	if len(stages) == 0 {
		return nil
	}
	return []domain.Listed{domain.ListedText(w.written(arg), stages)}
}

func (w *walker) upstream() (from [][]string, alone bool) {
	if w.fed.stage == nil || w.current.stmt != w.fed.stage {
		return nil, false
	}
	return w.fed.from, w.fed.alone
}

func (w *walker) define(known *domain.Definitions, name, text string) {
	if w.effort.Spend(1+len(known.Of(name))) && known.Add(name, text) {
		w.learned = true
	}
}

func (w *walker) declare(c *syntax.DeclClause) {
	assigns, refers, hides := slices.Concat(c.Assigns, c.Args), false, false
	exports := c.Variant != nil && c.Variant.Value == exportCommand
	plain := !slices.ContainsFunc(assigns, func(a *syntax.Assign) bool { return a.Name == nil })
	known := c.Variant != nil && !w.runsShellText(c.Variant.Value)
	declares := plain && known && w.script.DeclaresLocals(c.Variant.Value)
	local := plain && c.Variant != nil && (c.Variant.Value == localCommand || declares && w.inBody > 0)
	keeps := known && (slices.Contains(keepsVariable, c.Variant.Value) || declares)
	w.assignAll(w.values, assigns)
	if c.Variant != nil && !domain.SetsClearly(append([]string{c.Variant.Value}, w.declared(assigns)...)) {
		w.doubts()
	}
	for _, a := range assigns {
		if local && a.Name != nil {
			w.scoped = append(w.scoped, a.Name.Value)
			if a.Naked {
				w.forgets(a.Name.Value)
			}
		}
		if a.Naked && a.Name != nil && c.Variant != nil && c.Variant.Value == readonlyCommand && !strings.Contains(w.certain, marked(a.Name.Value)) {
			w.spoil(a.Name.Value)
		}
		if local {
			w.assignLocal(a, declares && w.inBody > 0)
			continue
		}
		w.assign(a, keeps)
		if a.Name == nil && a.Value != nil {
			word := w.value(a.Value)
			refers = refers || strings.HasPrefix(word, "-") && strings.Contains(word, "n")
			w.evaluating = w.evaluating || strings.HasPrefix(word, "-") && strings.Contains(word, "i") || subscriptedName.MatchString(word)
			hides = hides || exports && strings.HasPrefix(word, "-") && strings.Contains(word, "n") || strings.HasPrefix(word, "+") && strings.Contains(word, "x")
			w.expandsLater(word)
			w.assigned(word, w.origin(a.Value))
			name, target, assigns := strings.Cut(word, "=")
			switch {
			case refers && assigns && domain.Unread(word):
				w.spoil(anyVariable)
			case refers && assigns:
				w.refers(name, arrayName(target))
			}
			continue
		}
		if hides && a.Name != nil && a.Naked {
			w.values.Remove(a.Name.Value)
			w.changes(a.Name.Value)
		}
		if refers && !exports && a.Name != nil && a.Naked {
			w.spoil(anyVariable)
		}
		if !refers || a.Name == nil || a.Value == nil {
			continue
		}
		target := w.value(a.Value)
		if domain.Unread(target) {
			w.spoil(anyVariable)
			continue
		}
		w.refers(a.Name.Value, arrayName(target))
	}
}

func (w *walker) declared(assigns []*syntax.Assign) []string {
	var out []string
	for _, a := range assigns {
		switch {
		case a.Name != nil:
			out = append(out, a.Name.Value)
		case a.Value != nil && a.Value.Lit() != "" && a.Value.Lit() == w.value(a.Value):
			out = append(out, a.Value.Lit())
		case a.Value != nil:
			out = append(out, domain.UnreadWord(w.written(a.Value)))
		}
	}
	return out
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
	if input, ok := w.copiesInline(stage); ok {
		return input
	}
	return domain.Origin{Kind: domain.InputHidden, Text: w.printedText(stage)}.Or(stdin).Or(w.origin(stage))
}

func (w *walker) printedText(stage *syntax.Stmt) string {
	call, ok := stage.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) < 2 {
		return ""
	}
	words := w.words(call)
	if !slices.Contains(printers, words[0]) || slices.ContainsFunc(words, domain.Unread) {
		return ""
	}
	words = words[1:]
	if words[0] == "--" || len(words[0]) > 1 && words[0][0] == '-' && strings.Trim(words[0][1:], echoFlags) == "" {
		words = words[1:]
	}
	if len(words) == 0 {
		return ""
	}
	if printed, ok := printedStrings(words); ok {
		return printed
	}
	return shownInput(strings.ReplaceAll(strings.Join(words, " "), `\n`, "\n"))
}

func printedStrings(words []string) (string, bool) {
	format := printfBreaks.Replace(words[0])
	pieces := strings.Split(format, "%s")
	if len(words) < 2 || len(pieces) < 2 || strings.TrimSpace(strings.Join(pieces, "")) != "" {
		return "", false
	}
	var b strings.Builder
	for values := words[1:]; len(values) > 0 && b.Len() <= maxShownInput; {
		for _, piece := range pieces[:len(pieces)-1] {
			b.WriteString(piece)
			if len(values) > 0 {
				b.WriteString(values[0])
				values = values[1:]
			}
		}
		b.WriteString(pieces[len(pieces)-1])
	}
	return shownInput(b.String()), true
}

func shownInput(text string) string {
	if domain.Unread(text) || len(text) > maxShownInput {
		return ""
	}
	return text
}

func (w *walker) copiesInline(stage *syntax.Stmt) (domain.Origin, bool) {
	call, ok := stage.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) > 0 || len(stage.Redirs) != 1 || len(w.bodiesOf("cat")) > 0 {
		return domain.Origin{}, false
	}
	words := w.words(call)
	if len(words) == 0 || words[0] != "cat" || len(words) > 2 || len(words) == 2 && words[1] != "-" {
		return domain.Origin{}, false
	}
	r := stage.Redirs[0]
	input, redirects := w.redirected(r, domain.Origin{})
	return input, redirects && r.N == nil && input.Kind == domain.InputShown
}

func (w *walker) assign(a *syntax.Assign, keeps bool) {
	w.substitutions(a)
	found := w.notesText(a)
	w.evaluating = w.evaluating || a.Index != nil || found && (a.Name == nil || a.Name.Value == tracePrompt)
	if a.Name == nil {
		return
	}
	if !w.setsTemp(a, keeps) && !w.setsPlain(a, keeps) && (!a.Naked || !keeps) {
		w.spoil(a.Name.Value)
	}
	w.gives(a, keeps)
}

func (w *walker) gives(a *syntax.Assign, keeps bool) {
	if !a.Naked || !keeps {
		w.sets(a.Name.Value)
	}
	if !a.Naked || w.looped != nil || w.scripts[a.Name.Value] {
		w.changes(a.Name.Value)
	}
	if !a.Naked {
		w.expandsAssigned(a)
		w.notesSource(a)
		w.takesValues(a.Name.Value, a)
		w.listsAssigned(a)
		w.learn(a.Name.Value, w.origin(a))
	}
}

func (w *walker) listsAssigned(a *syntax.Assign) {
	if a.Value != nil {
		w.lists(a.Name.Value, w.foundIn(a.Value))
	}
	if a.Array != nil {
		for _, element := range a.Array.Elems {
			if element.Value != nil {
				w.lists(a.Name.Value, w.foundIn(element.Value))
			}
		}
	}
}

func (w *walker) sets(name string) {
	if name == homeVariable {
		w.homeKnown = false
	}
	if domain.ShellSettings(name) {
		w.lastStaysIn = true
		w.keepTraps(true)
	}
	w.expandWith(domain.GlobSettingsFrom(name))
}

func (w *walker) resets(name string) {
	w.sets(name)
	w.changeTo(name, domain.Origin{})
}

func (w *walker) assigned(word string, origin domain.Origin) {
	if name, assigns := domain.AssignedName(word); assigns {
		w.sets(name)
		w.values.Assign(name, domain.AssignedValue(word))
		w.changeTo(name, origin)
		w.holds(name, domain.AssignedValue(word))
	}
}

func (w *walker) computed(target syntax.ArithmExpr) {
	if word, ok := target.(*syntax.Word); ok {
		name := arrayName(w.value(word))
		w.resets(name)
	}
}

func (w *walker) computedText(word *syntax.Word) {
	text := w.value(word)
	if domain.Unread(text) {
		w.changeTo(text, domain.Origin{})
		return
	}
	w.expandsLater(text)
	for _, at := range computedNames.FindAllStringSubmatchIndex(text, -1) {
		if text[at[1]-1] == '=' && strings.HasPrefix(text[at[1]:], "=") {
			continue
		}
		name := text[max(at[2], at[4]):max(at[3], at[5])]
		w.resets(name)
	}
}

func (w *walker) assignAll(values *domain.Values, assigns []*syntax.Assign) {
	for _, a := range assigns {
		if a.Name != nil && !a.Naked {
			value := ""
			if a.Value != nil {
				value = w.value(a.Value)
			}
			values.Assign(a.Name.Value, value)
			w.assigns(a)
		}
	}
}

func (w *walker) words(c *syntax.CallExpr) []string {
	words, _ := w.callWords(c.Args)
	return words
}

func (w *walker) call(c *syntax.CallExpr, stdin domain.Origin) {
	for _, a := range c.Assigns {
		w.assign(a, len(c.Args) == 0)
	}
	for _, arg := range c.Args {
		w.substitutions(arg)
	}
	if len(c.Args) == 0 {
		w.assignAll(w.values, c.Assigns)
		return
	}
	stdin = stdin.Or(w.values.Of(domain.OpenFile(standardIn)))
	words, args := w.callWords(c.Args)
	settled := w.settledIn(words, args)
	origins := make([]domain.Origin, len(words))
	var downloaded, files, scripts []string
	patterns, temps, temporary, listed := map[string]string{}, map[string]domain.TempFile{}, map[string]string{}, w.reachable()
	for i, arg := range args {
		switch {
		case holdsPattern(arg):
			patterns[words[i]] = w.written(arg)
		case w.script.WrittenOut && strings.ContainsAny(words[i], domain.GlobChars) && !domain.Unread(words[i]):
			patterns[words[i]] = words[i]
		}
		if temp, own := w.ownTemp(arg); own {
			temps[words[i]] = temp
		}
		if path, inTemp := w.temporaryPath(arg); inTemp {
			temporary[words[i]] = path
		}
		listed = append(listed, w.listsIn(arg)...)
		origins[i] = w.origin(arg)
		if origins[i].Kind == domain.InputDownload {
			downloaded = append(downloaded, words[i])
		}
		if w.namesReadFile(arg) {
			files = append(files, words[i])
		}
		if w.namesScript(arg) {
			scripts = append(scripts, words[i])
		}
	}
	own := shellWords(words)
	if own[0] == waitCommand {
		own = w.startedLast(own, args[len(words)-len(own):])
	}
	for _, word := range words {
		if strings.HasPrefix(word, tracePrompt+"=") {
			w.expandsLater(word)
		}
	}
	if len(w.functions.Of(own[0])) > 0 {
		for _, arg := range args[len(words)-len(own)+1:] {
			w.lists(domain.PositionalValues, w.foundIn(arg))
		}
	}
	w.notesArguments(own, args[len(words)-len(own):])
	w.pinTrap(own, args)
	if !w.links && domain.MakesLinks(own) {
		w.links, w.learned = true, true
	}
	w.fills(domain.Call{Words: words, Settled: settled})
	upstream, piped := w.upstream()
	values, outer := w.values, w.given
	if len(c.Assigns) > 0 {
		if !w.runsShellText(own[0]) {
			values = values.Over()
		}
		w.assignAll(values, c.Assigns)
	}
	w.calls = append(w.calls, domain.Call{
		Place:       w.place,
		WrittenOut:  w.script.WrittenOut,
		Pick:        w.script.Pick,
		Given:       w.given,
		Stdin:       stdin,
		Values:      values,
		Replaced:    w.script.Replaced,
		Listed:      listed,
		Functions:   w.functions,
		Depth:       w.depth,
		Shell:       w.script.Shell,
		LastStaysIn: w.lastStaysIn,
		KeepsTraps:  w.keepsTraps,
		Globs:       w.globs,
		Captured:    w.captured,
		Words:       words,
		Patterns:    patterns,
		Temps:       temps,
		Temporary:   temporary,
		Settled:     settled,
		Downloaded:  downloaded,
		Files:       files,
		Scripts:     scripts,
		Upstream:    upstream,
		Piped:       piped,
		Read:        own[0] == "eval" || own[0] == "trap",
	})
	if w.passes == 1 && domain.Unread(own[0]) && w.mayBeSettled(args[len(words)-len(own)]) {
		w.learned = true
	} else {
		w.runsHere(own, origins[len(words)-len(own):], stdin)
	}
	for _, a := range c.Assigns {
		w.restores(outer, []string{a.Name.Value})
	}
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

func (w *walker) runsShellText(name string) bool {
	return name == "eval" || len(w.functions.Of(name)) > 0 || len(w.aliases.Of(name)) > 0
}

func (w *walker) runsHere(words []string, origins []domain.Origin, stdin domain.Origin) {
	name := words[0]
	w.expandWith(domain.GlobSettingsIn(words))
	names, all := domain.ResetsVariables(words)
	if all {
		w.spoil(anyVariable)
	}
	for _, changed := range names {
		w.resets(changed)
	}
	if !domain.SetsClearly(words) {
		w.doubts()
	}
	if slices.Contains(takesSubscripts, name) {
		w.evaluating = w.evaluating || name == "let" || slices.ContainsFunc(words[1:], subscriptedName.MatchString)
		for _, word := range words[1:] {
			w.expandsLater(word)
		}
	}
	if texts := w.aliases.Of(name); len(texts) > 0 && !w.expanding[name] {
		w.expanding[name] = true
		for _, text := range texts {
			w.within(spelled(text, words[1:]), func(file *syntax.File) { w.maybe(func() { w.stmts(file.Stmts, stdin) }) })
		}
		delete(w.expanding, name)
	}
	if bodies := w.functions.Of(name); len(bodies) > 0 {
		w.takesArguments(words[1:])
		w.learn(domain.PositionalValues, highest(origins[1:]))
		outer, scoped := w.given, w.scoped
		w.scoped = []string{domain.PositionalValues}
		w.holds(domain.PositionalValues, words[1:]...)
		for _, body := range bodies {
			w.visit(body, stdin)
		}
		w.restores(outer, w.scoped)
		w.scoped = scoped
	}
	switch name {
	case "eval":
		w.nested(spelled("", words[1:]), func(file *syntax.File) { w.maybe(func() { w.stmts(file.Stmts, stdin) }) })
	case "trap":
		text, onlyAtExit := domain.ReadTrap(words)
		text = domain.Spelled(text)
		w.setTrap(trap{text: text, onlyAtExit: onlyAtExit, certain: w.outlives(words[min(len(words), 2):]) + w.pins})
		if !onlyAtExit {
			w.round(func() {
				w.nested(text, func(file *syntax.File) { w.maybe(func() { w.stmts(file.Stmts, stdin) }) })
			})
		}
	case "alias":
		for _, word := range words[1:] {
			if alias, text, ok := strings.Cut(domain.Spelled(word), "="); ok {
				w.define(w.aliases, alias, text)
			}
		}
	case "shopt":
		w.keepTraps(domain.KeepsTraps(words))
		w.lastStaysIn = w.lastStaysIn || domain.StaysInShell(words)
	case "set":
		w.takesArguments(words[1:])
		w.keepTraps(domain.KeepsTraps(words))
		w.learn(domain.PositionalValues, highest(origins[1:]))
		w.setsArguments(words)
	case "shift":
		w.shifts(words)
	case "read":
		w.reads(words[1:], "dinNaptu", unnamedRead, stdin, w.readFrom(w.readInLoop))
		w.readGiven(words[1:])
	case "mapfile", "readarray":
		w.reads(words[1:], "dnOsucC", "MAPFILE", stdin, w.readFrom(w.changeTo))
		if slices.ContainsFunc(words[1:], func(word string) bool {
			return domain.Unread(word) || strings.HasPrefix(word, "-") && strings.Contains(word, "C")
		}) {
			w.spoil(anyVariable)
		}
	case "export", "declare", "typeset", "local", "readonly":
		if name != exportCommand && slices.ContainsFunc(words[1:], func(word string) bool { return strings.HasPrefix(word, "-") && strings.Contains(word, "n") }) {
			w.spoil(anyVariable)
		}
		for i, word := range words[1:] {
			w.assigned(word, origins[i+1])
		}
	case "unset":
		for _, word := range words[1:] {
			w.values.Remove(arrayName(word))
			w.spoil(arrayName(word))
			w.changes(arrayName(word))
			w.forgets(arrayName(word))
		}
	case "printf":
		if target, ok := printfTarget(words); ok {
			w.changeTo(target, highest(origins))
			if text, known := domain.PrintfText(printed(words)); known {
				w.holds(target, text)
			}
		}
	}
	if changesFolder(words) {
		w.changeFolder(words)
	}
}

func (w *walker) visit(body string, stdin domain.Origin) {
	if w.running[body] {
		return
	}
	key := visit{text: body, stdin: stdin, place: w.place.Key(), certain: w.certain, given: w.given, captured: w.captured}
	if left, visited := w.visited[key]; visited || !w.effort.Spend(1) {
		w.place, w.given = left.place, left.given
		for _, set := range left.traps {
			w.setTrap(set)
		}
		return
	}
	w.running[body] = w.script.WrittenOut
	w.visited[key] = departure{place: w.place, given: w.given}
	traps := w.traps
	w.traps = nil
	w.calling++
	w.inBody++
	w.within(body, func(file *syntax.File) { w.maybe(func() { w.stmts(file.Stmts, stdin) }) })
	w.calling--
	w.inBody--
	w.running[body] = false
	left := departure{place: w.place, traps: w.traps, given: w.given}
	w.visited[key], w.traps = left, traps
	for _, set := range left.traps {
		w.setTrap(set)
	}
}

func (w *walker) setTrap(set trap) {
	if set.text != "" && w.effort.Spend(1+len(w.traps)/trapsPerStep) && !slices.Contains(w.traps, set) {
		w.traps = append(w.traps, set)
	}
}

func (w *walker) keepTraps(keeps bool) {
	if keeps && !w.keepsTraps {
		w.keepsTraps, w.learned = true, true
	}
}

func (w *walker) expandWith(settings domain.GlobSettings) {
	if all := w.globs.With(settings); all != w.globs {
		w.globs, w.learned = all, true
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

func printed(words []string) []string {
	if words[1] == "-v" {
		return words[3:]
	}
	return words[2:]
}

func arrayName(target string) string {
	name, _, _ := strings.Cut(target, "[")
	return name
}

func (w *walker) readFrom(set func(name string, stdin domain.Origin)) func(name string, stdin domain.Origin) {
	return func(name string, stdin domain.Origin) {
		w.lists(name, w.feed)
		set(name, stdin)
	}
}

func (w *walker) readInLoop(name string, stdin domain.Origin) {
	w.change(name)
	w.expandWith(domain.GlobSettingsFrom(name))
	if w.looped != nil {
		w.looped[name] = !w.refed && (stdin.Kind == domain.InputShown || stdin.Kind == domain.InputHidden)
	}
	if w.scripts[name] {
		w.changes(name)
	}
	w.learn(name, stdin)
}

func (w *walker) namesReadFile(word *syntax.Word) bool {
	if len(w.looped) == 0 || w.refed {
		return false
	}
	var name strings.Builder
	read, unread := false, false
	for _, part := range word.Parts {
		quoted, ok := part.(*syntax.DblQuoted)
		if !ok || quoted.Dollar {
			_, literal := part.(*syntax.Lit)
			unread = unread || !literal
			name.WriteString(w.written(part))
			continue
		}
		for _, inner := range quoted.Parts {
			p, ok := inner.(*syntax.ParamExp)
			if ok && p.Param != nil && w.looped[p.Param.Value] && !w.changed[p.Param.Value] && plainParam(w.written(p), p.Param.Value) {
				read = true
				name.WriteString(readFileName)
				continue
			}
			unread = unread || ok
			name.WriteString(w.written(inner))
		}
	}
	text := name.String()
	if unread {
		text = domain.UnreadWord(text)
	}
	return read && !strings.HasPrefix(name.String(), "-") && domain.NamesFile(text)
}

func (w *walker) namesScript(word *syntax.Word) bool {
	if len(word.Parts) == 1 {
		if quoted, ok := word.Parts[0].(*syntax.DblQuoted); ok && !quoted.Dollar && len(quoted.Parts) == 1 {
			if p, ok := quoted.Parts[0].(*syntax.ParamExp); ok && p.Param != nil && plainParam(w.written(p), p.Param.Value) {
				return w.scripts[p.Param.Value] && !w.changed[p.Param.Value]
			}
		}
	}
	return strings.HasSuffix(strings.TrimRight(w.written(word), `"`), scriptSuffix) && !slices.ContainsFunc(word.Parts, w.mayBeWords)
}

func (w *walker) mayBeWords(part syntax.WordPart) bool {
	switch p := part.(type) {
	case *syntax.Lit, *syntax.SglQuoted:
		return false
	case *syntax.DblQuoted:
		return p.Dollar || slices.ContainsFunc(p.Parts, func(inner syntax.WordPart) bool {
			param, ok := inner.(*syntax.ParamExp)
			return ok && (param.Param == nil || !plainParam(w.written(param), param.Param.Value) || param.Param.Value == "@")
		})
	}
	return true
}

func plainParam(written, name string) bool {
	return written == "$"+name || written == "${"+name+"}"
}

func (w *walker) reads(args []string, takesValue, defaultName string, stdin domain.Origin, set func(name string, stdin domain.Origin)) {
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
		switch letters[at] {
		case readsArray:
			names = append(names, arrayName(value))
		case 'u':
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
		set(name, stdin)
	}
}

func changesFolder(words []string) bool {
	return slices.Contains(folderChanges, domain.ProgramKey(domain.Written(words[0])))
}

func (w *walker) changeFolder(words []string) {
	if domain.ProgramKey(domain.Written(words[0])) == "popd" {
		w.place = w.place.Enter()
		return
	}
	target := ""
	for _, word := range words[1:] {
		if !strings.HasPrefix(word, "-") || word == "-" {
			target = word
			break
		}
	}
	w.enters(target)
	atHome, ok := domain.InHome(target, w.home)
	w.place.Guessed = w.place.Guessed || !w.homeKnown && (target == "" || ok)
	switch {
	case target == "":
		target = w.home
	case target == "-":
		target = ""
	case domain.Unread(target) && ok:
		target = atHome
	}
	if !filepath.IsAbs(target) {
		w.steps++
	}
	if w.settled && w.place.Knows(target) {
		return
	}
	w.effort.Spend(1 + len(w.place.Folders))
	w.place = w.place.EnterReal(w.effort, w.root, target, w.links, w.realPath)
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

func (w *walker) substitutions(node syntax.Node) {
	if node == nil {
		return
	}
	syntax.Walk(node, func(n syntax.Node) bool {
		if !w.effort.Spend(1) {
			return false
		}
		switch x := n.(type) {
		case *syntax.CmdSubst:
			w.capturing(true, func() { w.apart(func() { w.stmts(x.Stmts, w.input()) }) })
			return false
		case *syntax.ProcSubst:
			var stdin domain.Origin
			if x.Op == syntax.CmdOut {
				stdin = domain.Origin{Kind: domain.InputHidden}.Or(w.current.stdin)
				if w.current.stmt != nil {
					stdin = stdin.Or(w.origin(w.current.stmt))
				}
			}
			w.capturing(true, func() { w.apart(func() { w.stmts(x.Stmts, stdin) }) })
			return false
		case *syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop:
			w.evaluates(x)
		case *syntax.ParamExp:
			if x.Index != nil || x.Slice != nil {
				w.evaluates(x)
			}
			if x.Param != nil && x.Exp != nil && x.Exp.Word != nil && (x.Exp.Op == syntax.AssignUnset || x.Exp.Op == syntax.AssignUnsetOrNull) {
				w.changeTo(x.Param.Value, w.origin(x.Exp.Word))
				if x.Excl {
					w.spoil(anyVariable)
				}
			}
		case *syntax.LetClause:
			w.evaluates(x)
			for _, expr := range x.Exprs {
				if word, ok := expr.(*syntax.Word); ok {
					w.computedText(word)
				}
			}
		case *syntax.UnaryTest:
			if x.Op != syntax.TsVarSet {
				break
			}
			w.evaluates(x)
			if word, ok := x.X.(*syntax.Word); ok && strings.Contains(w.written(word), "[") {
				w.doubts()
				w.expandsLater(w.value(word))
			}
		case *syntax.BinaryTest:
			if slices.Contains(numberTests, x.Op) {
				w.evaluates(x)
			}
			for _, side := range []syntax.TestExpr{x.X, x.Y} {
				if word, ok := side.(*syntax.Word); ok && slices.Contains(numberTests, x.Op) && !domain.Unread(w.value(word)) {
					w.computedText(word)
				}
			}
		case *syntax.BinaryArithm:
			if slices.Contains(arithmeticAssigns, x.Op) {
				w.computed(x.X)
			}
		case *syntax.UnaryArithm:
			if x.Op == syntax.Inc || x.Op == syntax.Dec {
				w.computed(x.X)
			}
		}
		return true
	})
}

func (w *walker) value(word *syntax.Word) string {
	text := w.expanded(word)
	if !domain.Unread(text) && w.script.HoldsReplaced(text) {
		return domain.AddedWord(text)
	}
	return text
}

func holdsPattern(word *syntax.Word) bool {
	return slices.ContainsFunc(word.Parts, func(part syntax.WordPart) bool {
		lit, ok := part.(*syntax.Lit)
		return ok && strings.ContainsAny(lit.Value, domain.GlobChars)
	})
}

func expandsBraces(word *syntax.Word) bool {
	split := syntax.Word{Parts: slices.Clone(word.Parts)}
	return syntax.SplitBraces(&split)
}

func (w *walker) expanded(word *syntax.Word) string {
	if expandsBraces(word) {
		return w.unread(word)
	}
	var b strings.Builder
	for i, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if domain.BraceExpands(p.Value) {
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
					text, known := w.paramText(q)
					if !known {
						return w.unread(word)
					}
					b.WriteString(text)
				default:
					return w.unread(word)
				}
			}
		case *syntax.ParamExp:
			text, known := w.paramText(p)
			if !known {
				return w.unread(word)
			}
			b.WriteString(w.unquoted(text))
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

func (w *walker) paramText(p *syntax.ParamExp) (string, bool) {
	if w.homeParam(p) {
		return w.home, true
	}
	w.valued = w.valued || !w.place.AfterCd && plainParam(w.written(p), workingFolder)
	return w.valueGiven(p)
}

func (w *walker) homeParam(p *syntax.ParamExp) bool {
	return w.homeKnown && plainParam(w.written(p), homeVariable)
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
