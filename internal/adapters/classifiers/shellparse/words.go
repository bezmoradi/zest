package shellparse

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxAlternatives = 4096
	maxBases        = 32
	maxSequence     = 256
	globMetas       = "*?["
	numberPattern   = "[-0-9]*"
	opaqueMark      = "\x00"
	mktempName      = "tmp.XXXXXXXXXX"
	previousFolder  = "-"
	defaultTemp     = "/tmp"
)

var (
	nameAssigners   = []string{"read", "mapfile", "readarray", "getopts", "wait"}
	numberSetters   = []string{"let"}
	wholeScript     = []string{"source", ".", "eval"}
	commandSwappers = []string{"alias", "hash", "enable"}
	folderChanges   = []string{"cd", "pushd"}
	optionSetters   = []string{"shopt", "setopt"}
	referenceDecls  = []string{"declare", "typeset", "local", "nameref"}
	argsChangers    = []string{"shift"}
	numberSpecial   = []string{"?", "#", "$", "!"}
	numberShell     = []string{"RANDOM", "SRANDOM", "SECONDS", "LINENO", "PPID", "UID", "EUID", "BASHPID", "SHLVL", "OPTIND", "HISTCMD", "EPOCHSECONDS"}
	shellNames      = []string{"OLDPWD", "OPTARG", "OPTERR", "HOSTNAME", "HOSTTYPE", "MACHTYPE", "OSTYPE", "DIRSTACK", "GROUPS", "IFS", "PS1", "PS2", "PS3", "PS4", "SHELLOPTS", "EPOCHREALTIME", "FUNCNAME", "PIPESTATUS", "REPLY", "MAPFILE", "HISTFILE", "COPROC", "GIT_NO_LAZY_FETCH"}
	shellPrefixes   = []string{"BASH", "COMP_", "GIT_CONFIG_"}
)

type cdScope struct {
	after, until uint
	bases        []string
}

type expander struct {
	root, home string
	lookup     func(string) (string, bool)
	assigned   map[string][]string
	unknown    map[string]bool
	opaque     map[string]bool
	baseOpaque bool
	cdTargets  [][2]uint
	cdOpaque   syntax.Node
	baseFailed bool
	cdCalls    []uint
	scopes     []cdScope
	tmpdirSet  bool
	basesReady bool
	numeric    map[string]bool
	anything   bool
	changesDir bool
	bases      []string
	unclear    bool
	splitting  bool
	args       []string
	catSwapped bool
	shadowed   map[string]bool
}

func newExpander(file *syntax.File, root, home string, lookup func(string) (string, bool), args, inherited []string) *expander {
	e := &expander{root: root, home: home, lookup: lookup, assigned: map[string][]string{}, unknown: map[string]bool{}, opaque: map[string]bool{}, numeric: map[string]bool{}, shadowed: map[string]bool{}, args: args}
	for _, name := range inherited {
		e.unknown[name] = true
		e.shadowed[name] = true
		e.sets(name)
	}
	e.collectNames(file)
	e.settle(file)
	e.collectBases(file)
	return e
}

func (e *expander) markAssigned(name string) {
	if _, ok := e.assigned[name]; !ok {
		e.assigned[name] = nil
	}
}

func (e *expander) collectNames(file *syntax.File) {
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Assign:
			if n.Name != nil {
				e.markAssigned(n.Name.Value)
				e.sets(n.Name.Value)
			}
		case *syntax.DeclClause:
			e.declNames(n)
		case *syntax.WordIter:
			e.markAssigned(n.Name.Value)
		case *syntax.BinaryArithm:
			if assignsArithm(n.Op) {
				e.markNumeric(n.X)
			}
		case *syntax.UnaryArithm:
			if n.Op == syntax.Inc || n.Op == syntax.Dec {
				e.markNumeric(n.X)
			}
		case *syntax.CallExpr:
			e.callNames(n)
			e.envNames(n)
		case *syntax.FuncDecl:
			e.args = nil
			e.catSwapped = e.catSwapped || n.Name == nil || domain.ProgramKey(n.Name.Value) == "cat"
		}
		return true
	})
}

func (e *expander) declNames(d *syntax.DeclClause) {
	if d.Variant == nil || !slices.Contains(referenceDecls, d.Variant.Value) {
		return
	}
	reference := d.Variant.Value == "nameref"
	for _, a := range d.Args {
		if a.Naked && a.Name == nil {
			option, ok := plainLiteral(a.Value)
			if !ok || strings.HasPrefix(option, "-") && strings.Contains(option, "n") {
				reference = true
			}
		}
	}
	if !reference {
		return
	}
	for _, a := range d.Args {
		if a.Name != nil {
			e.unknown[a.Name.Value] = true
		}
	}
}

func assignsArithm(op syntax.BinAritOperator) bool {
	switch op {
	case syntax.Assgn, syntax.AddAssgn, syntax.SubAssgn, syntax.MulAssgn, syntax.QuoAssgn, syntax.RemAssgn, syntax.AndAssgn, syntax.OrAssgn, syntax.XorAssgn, syntax.ShlAssgn, syntax.ShrAssgn:
		return true
	}
	return false
}

func (e *expander) markNumeric(x syntax.ArithmExpr) {
	if w, ok := x.(*syntax.Word); ok {
		if name, ok := plainLiteral(w); ok {
			e.numeric[name] = true
		}
	}
}

func (e *expander) callNames(call *syntax.CallExpr) {
	words := unwrapped(wordTexts(call.Args))
	if len(words) == 0 {
		return
	}
	program := domain.ProgramKey(words[0])
	e.catSwapped = e.catSwapped || slices.Contains(commandSwappers, program)
	switch {
	case slices.Contains(wholeScript, program):
		e.anything = true
	case slices.Contains(folderChanges, program):
		e.changesDir = true
	case slices.Contains(optionSetters, program):
		e.unclear = true
	case slices.Contains(domain.Shells(), program):
		e.unclear = e.unclear || slices.ContainsFunc(words[1:], func(w string) bool {
			return w == "-O" || w == "+O" || strings.HasPrefix(w, "-O") || strings.HasPrefix(w, "+O")
		})
	case slices.Contains(argsChangers, program):
		e.args = nil
	case program == "set":
		if slices.ContainsFunc(words[1:], setsArgs) {
			e.args = nil
		}
	case slices.Contains(nameAssigners, program):
		for _, w := range words[1:] {
			e.unknown[w] = true
			e.sets(w)
		}
	case slices.Contains(numberSetters, program):
		for _, w := range words[1:] {
			name, _, _ := strings.Cut(w, "=")
			e.numeric[strings.TrimRight(name, "+-*/%<>&|^")] = true
		}
	case program == "printf":
		for i, w := range words[1:] {
			if w == "-v" && i+2 < len(words) {
				e.unknown[words[i+2]] = true
				e.sets(words[i+2])
			}
		}
	case program == "unset":
		e.tmpdirSet = e.tmpdirSet || slices.Contains(words[1:], "TMPDIR")
		for _, w := range words[1:] {
			e.assigned[w] = append(e.assigned[w], "")
		}
	}
}

func (e *expander) sets(name string) {
	e.splitting = e.splitting || name == "IFS"
	e.catSwapped = e.catSwapped || name == "PATH"
	e.unclear = e.unclear || name == "GLOBIGNORE" || name == "CDPATH"
	e.tmpdirSet = e.tmpdirSet || name == "TMPDIR"
}

func (e *expander) envNames(call *syntax.CallExpr) {
	for _, w := range call.Args {
		if len(w.Parts) == 0 {
			continue
		}
		lit, ok := w.Parts[0].(*syntax.Lit)
		if !ok {
			continue
		}
		if name, _, ok := strings.Cut(lit.Value, "="); ok && validName(name) {
			e.shadowed[name] = true
		}
	}
}

func (e *expander) shadowedNames() []string {
	names := map[string]bool{}
	for name := range e.assigned {
		names[name] = true
	}
	for _, set := range []map[string]bool{e.unknown, e.opaque, e.numeric, e.shadowed} {
		for name := range set {
			names[name] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

func (e *expander) settle(file *syntax.File) {
	for range 4 {
		changed := false
		syntax.Walk(file, func(node syntax.Node) bool {
			switch n := node.(type) {
			case *syntax.Assign:
				changed = e.assign(n) || changed
			case *syntax.WordIter:
				changed = e.iterate(n) || changed
			}
			return true
		})
		if !changed {
			return
		}
	}
	for name := range e.assigned {
		e.unknown[name] = true
	}
}

func (e *expander) assign(a *syntax.Assign) bool {
	if a.Name == nil || a.Naked {
		return false
	}
	name := a.Name.Value
	if a.Array != nil || a.Index != nil || a.Append {
		return e.markUnknown(name)
	}
	if a.Value == nil {
		return e.add(name, []string{""})
	}
	values, ok := e.word(a.Value, true, true)
	switch {
	case !ok:
		return e.markUnknown(name)
	case isOpaque(values):
		return e.markOpaque(name)
	}
	return e.add(name, values)
}

func (e *expander) iterate(it *syntax.WordIter) bool {
	name := it.Name.Value
	if !it.InPos.IsValid() {
		return e.markUnknown(name)
	}
	var values []string
	for _, w := range it.Items {
		items, ok := e.word(w, false, false)
		if !ok {
			return e.markUnknown(name)
		}
		if isOpaque(items) {
			return e.markOpaque(name)
		}
		values = append(values, items...)
	}
	return e.add(name, values)
}

func (e *expander) markUnknown(name string) bool {
	if e.unknown[name] {
		return false
	}
	e.unknown[name] = true
	return true
}

func (e *expander) markOpaque(name string) bool {
	if e.opaque[name] {
		return false
	}
	e.opaque[name] = true
	return true
}

func isOpaque(values []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, opaqueMark) })
}

func (e *expander) add(name string, values []string) bool {
	changed := false
	for _, v := range values {
		if !slices.Contains(e.assigned[name], v) {
			e.assigned[name] = append(e.assigned[name], v)
			changed = true
		}
	}
	if len(e.assigned[name]) > maxAlternatives {
		return e.markUnknown(name)
	}
	return changed
}

func (e *expander) collectBases(file *syntax.File) {
	e.bases = []string{filepath.Clean(e.root)}
	targetsOf := map[*syntax.CallExpr][]string{}
	syntax.Walk(file, func(node syntax.Node) bool {
		call, ok := node.(*syntax.CallExpr)
		if !ok {
			return true
		}
		args := unwrappedWords(call.Args)
		if len(args) == 0 {
			return true
		}
		program, ok := wordText(args[0])
		if ok && domain.ProgramKey(program) == "eval" && evalChangesDir(args[1:]) {
			e.opaqueBase(call)
			return true
		}
		if !ok || !slices.Contains(folderChanges, domain.ProgramKey(program)) {
			return true
		}
		e.cdCalls = append(e.cdCalls, call.Pos().Offset())
		targets := args[1:]
		for len(targets) > 0 {
			if t, ok := wordText(targets[0]); ok && strings.HasPrefix(t, "-") && t != previousFolder {
				targets = targets[1:]
				continue
			}
			break
		}
		if len(targets) == 0 {
			e.addBase(e.home)
			targetsOf[call] = []string{filepath.Clean(e.home)}
			return true
		}
		if t, ok := wordText(targets[0]); ok && t == previousFolder {
			e.opaqueBase(targets[0])
			return true
		}
		paths, opaque, ok := e.paths(targets[0])
		switch {
		case !ok:
			e.unclear = true
			return true
		case opaque:
			e.opaqueBase(targets[0])
			return true
		}
		for _, p := range paths {
			e.addBase(p)
		}
		targetsOf[call] = paths
		return true
	})
	syntax.Walk(file, func(node syntax.Node) bool {
		bin, ok := node.(*syntax.BinaryCmd)
		if !ok || bin.Op != syntax.AndStmt {
			return true
		}
		left := bin.X
		for {
			inner, ok := left.Cmd.(*syntax.BinaryCmd)
			if !ok || inner.Op != syntax.AndStmt {
				break
			}
			left = inner.Y
		}
		call, ok := left.Cmd.(*syntax.CallExpr)
		if !ok || left.Negated || left.Background || len(left.Redirs) != 0 {
			return true
		}
		if targets, ok := targetsOf[call]; ok && len(targets) > 0 {
			e.scopes = append(e.scopes, cdScope{after: call.End().Offset(), until: bin.End().Offset(), bases: targets})
		}
		return true
	})
	e.basesReady = true
}

func (e *expander) opaqueBase(n syntax.Node) {
	e.baseOpaque = true
	if e.cdOpaque == nil {
		e.cdOpaque = n
	}
	e.cdTargets = append(e.cdTargets, [2]uint{n.Pos().Offset(), n.End().Offset()})
}

func evalChangesDir(args []*syntax.Word) bool {
	for _, w := range args {
		text, ok := wordText(w)
		if !ok {
			return true
		}
		tokens := strings.FieldsFunc(text, func(r rune) bool {
			return r != '_' && r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if slices.ContainsFunc(tokens, func(t string) bool { return slices.Contains(folderChanges, t) || t == "popd" }) {
			return true
		}
	}
	return false
}

func (e *expander) basesAt(offset uint) []string {
	var best *cdScope
	for i := range e.scopes {
		scope := &e.scopes[i]
		if scope.after < offset && offset <= scope.until && (best == nil || scope.after > best.after) {
			best = scope
		}
	}
	if best == nil || slices.ContainsFunc(e.cdCalls, func(at uint) bool { return best.after <= at && at < offset }) {
		return e.bases
	}
	return best.bases
}

func (e *expander) addBase(path string) {
	path = filepath.Clean(path)
	if slices.Contains(e.bases, path) {
		return
	}
	if len(e.bases) == maxBases {
		e.unclear = true
		return
	}
	e.bases = append(e.bases, path)
}

func unwrappedWords(args []*syntax.Word) []*syntax.Word {
	texts := wordTexts(args)
	kept := unwrapped(texts)
	return args[len(args)-len(kept):]
}

func (e *expander) paths(w *syntax.Word) ([]string, bool, bool) {
	patterns, ok := e.word(w, false, false)
	if !ok {
		return nil, false, false
	}
	if isOpaque(patterns) {
		return nil, true, true
	}
	var out []string
	for _, p := range patterns {
		if p == "" || strings.HasPrefix(p, "-") {
			continue
		}
		if e.baseOpaque && !filepath.IsAbs(p) && !e.inCdTarget(w) {
			e.baseFailed = true
			return nil, false, false
		}
		for _, located := range e.locate(p, e.basesAt(w.Pos().Offset())) {
			out = append(out, globbed(located)...)
		}
	}
	return out, false, true
}

func (e *expander) inCdTarget(w *syntax.Word) bool {
	return slices.ContainsFunc(e.cdTargets, func(span [2]uint) bool {
		return span[0] <= w.Pos().Offset() && w.End().Offset() <= span[1]
	})
}

func (e *expander) textPaths(text string, offset uint) ([]string, bool) {
	if strings.HasPrefix(text, "~") {
		user, rest, _ := strings.Cut(text[1:], "/")
		if user != "" || e.home == "" {
			return nil, false
		}
		text = filepath.Join(e.home, rest)
	}
	if e.baseOpaque && !filepath.IsAbs(text) {
		e.baseFailed = true
		return nil, false
	}
	var out []string
	for _, located := range e.locate(escapeGlob(text), e.basesAt(offset)) {
		out = append(out, withReal(unescapeGlob(located))...)
	}
	return out, true
}

func (e *expander) locate(pattern string, bases []string) []string {
	if filepath.IsAbs(pattern) {
		return []string{pattern}
	}
	out := make([]string, 0, len(bases))
	for _, base := range bases {
		out = append(out, filepath.Join(escapeGlob(base), pattern))
	}
	return out
}

func globbed(pattern string) []string {
	if !hasGlob(pattern) {
		return withReal(unescapeGlob(pattern))
	}
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return withReal(unescapeGlob(pattern))
	}
	var out []string
	for _, m := range matches {
		if !hiddenFromGlob(pattern, m) {
			out = append(out, withReal(m)...)
		}
	}
	if len(out) == 0 {
		return withReal(unescapeGlob(pattern))
	}
	return out
}

func hiddenFromGlob(pattern, match string) bool {
	patterns := strings.Split(filepath.ToSlash(pattern), "/")
	names := strings.Split(filepath.ToSlash(match), "/")
	if len(patterns) != len(names) {
		return false
	}
	for i, name := range names {
		p := patterns[i]
		if hasGlob(p) && strings.HasPrefix(name, ".") && !strings.HasPrefix(p, ".") && !strings.HasPrefix(p, `\.`) {
			return true
		}
	}
	return false
}

func withReal(path string) []string {
	path = filepath.Clean(path)
	if real, ok := contain.RealPath(path); ok && real != path {
		return []string{path, real}
	}
	return []string{path}
}

func (e *expander) word(w *syntax.Word, quoted, assignment bool) ([]string, bool) {
	if w == nil {
		return []string{""}, true
	}
	if !quoted && !assignment {
		syntax.SplitBraces(w)
	}
	if len(e.args) > 2 && spreads(w) && !wholeSpread(w) {
		return nil, false
	}
	out := []string{""}
	for i, part := range w.Parts {
		alts, ok := e.part(part, i == 0, quoted, assignment)
		if !ok {
			return nil, false
		}
		if isOpaque(alts) {
			return []string{opaqueMark}, true
		}
		out = product(out, alts)
		if len(out) > maxAlternatives {
			return nil, false
		}
	}
	return out, true
}

func product(heads, tails []string) []string {
	out := make([]string, 0, len(heads)*len(tails))
	for _, h := range heads {
		for _, t := range tails {
			out = append(out, h+t)
		}
	}
	return out
}

func (e *expander) part(part syntax.WordPart, first, quoted, assignment bool) ([]string, bool) {
	switch p := part.(type) {
	case *syntax.Lit:
		return e.literal(p.Value, first, quoted, assignment)
	case *syntax.SglQuoted:
		if p.Dollar && strings.Contains(p.Value, `\`) {
			return nil, false
		}
		return []string{escapeGlob(p.Value)}, true
	case *syntax.DblQuoted:
		return e.quoted(p.Parts)
	case *syntax.ParamExp:
		return e.param(p, quoted || assignment)
	case *syntax.BraceExp:
		return e.braces(p)
	case *syntax.ProcSubst:
		return []string{"/dev/fd/63"}, true
	case *syntax.ExtGlob:
		return []string{"*"}, true
	case *syntax.ArithmExp:
		return []string{numberPattern}, true
	case *syntax.CmdSubst:
		return e.substitution(p)
	}
	return nil, false
}

func (e *expander) substitution(c *syntax.CmdSubst) ([]string, bool) {
	if dir, ok := e.mktemp(c); ok {
		return []string{escapeGlob(filepath.Join(dir, mktempName))}, true
	}
	return []string{opaqueMark}, true
}

func (e *expander) mktemp(c *syntax.CmdSubst) (string, bool) {
	if len(c.Stmts) != 1 || len(c.Last) != 0 {
		return "", false
	}
	s := c.Stmts[0]
	if s.Negated || s.Background || s.Coprocess || len(s.Redirs) != 0 {
		return "", false
	}
	call, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) != 0 || len(call.Args) == 0 {
		return "", false
	}
	for i, w := range call.Args {
		text, ok := plainLiteral(w)
		if !ok || i == 0 && text != "mktemp" || i > 0 && text != "-d" && text != "-q" {
			return "", false
		}
	}
	if e.catSwapped || e.anything || e.tmpdirSet {
		return "", false
	}
	dir, ok := e.lookup("TMPDIR")
	if !ok || dir == "" {
		dir = defaultTemp
	}
	if !filepath.IsAbs(dir) {
		return "", false
	}
	return dir, true
}

func (e *expander) quoted(parts []syntax.WordPart) ([]string, bool) {
	out := []string{""}
	for _, inner := range parts {
		var alts []string
		switch p := inner.(type) {
		case *syntax.Lit:
			alts = []string{escapeGlob(unescape(p.Value, true))}
		case *syntax.ParamExp:
			values, ok := e.param(p, true)
			if !ok {
				return nil, false
			}
			alts = values
		case *syntax.ArithmExp:
			alts = []string{numberPattern}
		case *syntax.CmdSubst:
			text, ok := heredocText(p)
			switch {
			case ok && e.catSwapped:
				return nil, false
			case ok:
				alts = []string{escapeGlob(text)}
			default:
				subst, _ := e.substitution(p)
				alts = subst
			}
		default:
			return nil, false
		}
		out = product(out, alts)
		if len(out) > maxAlternatives {
			return nil, false
		}
	}
	return out, true
}

func (e *expander) literal(text string, first, quoted, assignment bool) ([]string, bool) {
	if first && !quoted && strings.HasPrefix(text, "~") {
		user, rest, slash := strings.Cut(text[1:], "/")
		if user != "" {
			return nil, false
		}
		text = escapeGlob(e.home)
		if slash {
			text += "/" + rest
		}
		return []string{text}, true
	}
	if assignment {
		expanded, ok := e.tildes(unescape(text, false), first)
		if !ok {
			return nil, false
		}
		return []string{expanded}, true
	}
	if quoted {
		return []string{escapeGlob(unescape(text, true))}, true
	}
	if name, value, ok := strings.Cut(text, "="); ok && first && strings.HasPrefix(value, "~") && assignmentShaped(name) {
		expanded, ok := e.tildes(value, true)
		if !ok {
			return nil, false
		}
		return []string{patternText(name+"=") + expanded}, true
	}
	return []string{patternText(text)}, true
}

func assignmentShaped(name string) bool {
	return validName(name) || strings.HasPrefix(name, "-") && len(name) > 1
}

func (e *expander) tildes(text string, leading bool) (string, bool) {
	parts := strings.Split(text, ":")
	for i, part := range parts {
		if !strings.HasPrefix(part, "~") || i == 0 && !leading {
			parts[i] = escapeGlob(part)
			continue
		}
		user, rest, slash := strings.Cut(part[1:], "/")
		if user != "" {
			return "", false
		}
		parts[i] = escapeGlob(e.home)
		if slash {
			parts[i] += "/" + escapeGlob(rest)
		}
	}
	return strings.Join(parts, ":"), true
}

func patternText(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\\' && i+1 < len(text) {
			i++
			if text[i] != '\n' {
				b.WriteString(escapeGlob(string(text[i])))
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func (e *expander) param(p *syntax.ParamExp, quoted bool) ([]string, bool) {
	if p.Param == nil || p.Excl || p.Length || p.Width || p.Index != nil || p.Slice != nil || p.Repl != nil || p.Names != 0 {
		return nil, false
	}
	values, ok := e.variable(p.Param.Value)
	if ok && isOpaque(values) {
		return []string{opaqueMark}, true
	}
	if !ok || !quoted && e.splitting {
		return nil, false
	}
	if p.Exp != nil {
		if values, ok = removeAffix(values, p.Exp); !ok {
			return nil, false
		}
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if quoted {
			out = append(out, v)
			continue
		}
		if strings.ContainsFunc(unescapeGlob(v), unicode.IsSpace) {
			return nil, false
		}
		out = append(out, activateGlob(v))
	}
	return out, true
}

func removeAffix(values []string, exp *syntax.Expansion) ([]string, bool) {
	pattern, ok := affixPattern(exp.Word)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		raw := unescapeGlob(v)
		if escapeGlob(raw) != v {
			return nil, false
		}
		cut, ok := trimAffix(raw, pattern, exp.Op)
		if !ok {
			return nil, false
		}
		out = append(out, escapeGlob(cut))
	}
	return out, true
}

func affixPattern(w *syntax.Word) (string, bool) {
	if w == nil || len(w.Parts) == 0 {
		return "", true
	}
	if len(w.Parts) != 1 {
		return "", false
	}
	lit, ok := w.Parts[0].(*syntax.Lit)
	if !ok || strings.ContainsAny(lit.Value, `[]\`) {
		return "", false
	}
	return lit.Value, true
}

func trimAffix(value, pattern string, op syntax.ParExpOperator) (string, bool) {
	cuts := make([]int, 0, len(value)+1)
	for i := range value {
		cuts = append(cuts, i)
	}
	cuts = append(cuts, len(value))
	switch op {
	case syntax.RemSmallPrefix, syntax.RemLargePrefix:
		if op == syntax.RemLargePrefix {
			slices.Reverse(cuts)
		}
		for _, i := range cuts {
			if wildcardMatch(pattern, value[:i]) {
				return value[i:], true
			}
		}
	case syntax.RemSmallSuffix, syntax.RemLargeSuffix:
		if op == syntax.RemSmallSuffix {
			slices.Reverse(cuts)
		}
		for _, i := range cuts {
			if wildcardMatch(pattern, value[i:]) {
				return value[:i], true
			}
		}
	default:
		return "", false
	}
	return value, true
}

func wildcardMatch(pattern, text string) bool {
	p, t := []rune(pattern), []rune(text)
	pi, ti, star, mark := 0, 0, -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]):
			pi++
			ti++
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ti
			pi++
		case star >= 0:
			pi, mark = star+1, mark+1
			ti = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

func setsArgs(word string) bool {
	return word == "--" || word == "-" || !strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "+")
}

func shellSets(name string) bool {
	return slices.Contains(shellNames, name) || slices.ContainsFunc(shellPrefixes, func(prefix string) bool {
		return strings.HasPrefix(name, prefix) && name != "BASHPID"
	})
}

func (e *expander) special(name string) ([]string, bool) {
	if slices.Contains(numberSpecial, name) {
		return []string{numberPattern}, true
	}
	if e.anything || e.args == nil {
		return nil, false
	}
	var rest []string
	if len(e.args) > 1 {
		rest = e.args[1:]
	}
	switch name {
	case "0":
		if len(e.args) == 0 {
			return nil, false
		}
		return []string{escapeGlob(e.args[0])}, true
	case "@":
		if len(rest) == 0 {
			return []string{""}, true
		}
		out := make([]string, len(rest))
		for i, arg := range rest {
			out[i] = escapeGlob(arg)
		}
		return out, true
	case "*":
		return []string{escapeGlob(strings.Join(rest, " "))}, true
	}
	n, err := strconv.Atoi(name)
	if err != nil || n < 1 {
		return nil, false
	}
	if n <= len(rest) {
		return []string{escapeGlob(rest[n-1])}, true
	}
	return []string{""}, true
}

func specialName(name string) bool {
	if name == "" {
		return false
	}
	if strings.Trim(name, "0123456789") == "" {
		return true
	}
	return slices.Contains(numberSpecial, name) || name == "@" || name == "*" || name == "-"
}

func (e *expander) variable(name string) ([]string, bool) {
	if specialName(name) {
		return e.special(name)
	}
	if e.anything || e.unknown[name] || !validName(name) {
		return nil, false
	}
	if e.opaque[name] {
		return []string{opaqueMark}, true
	}
	if e.numeric[name] {
		return []string{numberPattern}, true
	}
	var values []string
	switch name {
	case "HOME":
		values = append(values, escapeGlob(e.home))
	case "PWD":
		if !e.changesDir {
			values = append(values, escapeGlob(e.root))
			break
		}
		if !e.basesReady || e.baseOpaque || e.unclear {
			return nil, false
		}
		for _, base := range e.bases {
			values = append(values, escapeGlob(base))
		}
	default:
		if slices.Contains(numberShell, name) {
			values = append(values, numberPattern)
		} else if v, ok := e.lookup(name); ok {
			values = append(values, escapeGlob(v))
		} else if shellSets(name) {
			return nil, false
		}
	}
	if assigned, ok := e.assigned[name]; ok {
		values = append(values, assigned...)
	}
	if len(values) == 0 {
		return nil, false
	}
	return values, true
}

func validName(name string) bool {
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		return false
	}
	for _, r := range name {
		if r != '_' && (r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

func (e *expander) braces(b *syntax.BraceExp) ([]string, bool) {
	if b.Sequence {
		return sequence(b.Elems)
	}
	var out []string
	for _, w := range b.Elems {
		alts, ok := e.word(w, false, false)
		if !ok {
			return nil, false
		}
		out = append(out, alts...)
	}
	return out, true
}

func sequence(elems []*syntax.Word) ([]string, bool) {
	if len(elems) < 2 {
		return nil, false
	}
	var ends [2]string
	for i := range ends {
		text, ok := plainLiteral(elems[i])
		if !ok {
			return nil, false
		}
		ends[i] = text
	}
	from, err1 := strconv.Atoi(ends[0])
	to, err2 := strconv.Atoi(ends[1])
	if err1 != nil || err2 != nil {
		if len(ends[0]) != 1 || len(ends[1]) != 1 {
			return nil, false
		}
		from, to = int(ends[0][0]), int(ends[1][0])
		return steps(from, to, func(n int) string { return escapeGlob(string(rune(n))) })
	}
	return steps(from, to, func(n int) string { return numberPattern })
}

func steps(from, to int, text func(int) string) ([]string, bool) {
	if max(from, to)-min(from, to) >= maxSequence {
		return nil, false
	}
	step := 1
	if to < from {
		step = -1
	}
	var out []string
	for n := from; ; n += step {
		if v := text(n); !slices.Contains(out, v) {
			out = append(out, v)
		}
		if n == to {
			return out, true
		}
	}
}

func hasGlob(pattern string) bool {
	for i := 0; i < len(pattern); i++ {
		switch {
		case pattern[i] == '\\':
			i++
		case strings.IndexByte(globMetas, pattern[i]) >= 0:
			return true
		}
	}
	return false
}

func escapeGlob(text string) string {
	if !strings.ContainsAny(text, globMetas+`\`) {
		return text
	}
	var b strings.Builder
	for _, r := range text {
		if strings.ContainsRune(globMetas+`\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func unescapeGlob(pattern string) string {
	if !strings.Contains(pattern, `\`) {
		return pattern
	}
	var b strings.Builder
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == '\\' && i+1 < len(pattern) {
			i++
		}
		b.WriteByte(pattern[i])
	}
	return b.String()
}

func activateGlob(pattern string) string {
	var b strings.Builder
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == '\\' && i+1 < len(pattern) && strings.IndexByte(globMetas, pattern[i+1]) >= 0 {
			continue
		}
		b.WriteByte(pattern[i])
	}
	return b.String()
}

func spreadParam(part syntax.WordPart) bool {
	p, ok := part.(*syntax.ParamExp)
	return ok && p.Param != nil && p.Param.Value == "@"
}

func spreads(w *syntax.Word) bool {
	for _, part := range w.Parts {
		if spreadParam(part) {
			return true
		}
		if q, ok := part.(*syntax.DblQuoted); ok && slices.ContainsFunc(q.Parts, spreadParam) {
			return true
		}
	}
	return false
}

func wholeSpread(w *syntax.Word) bool {
	if len(w.Parts) != 1 {
		return false
	}
	if q, ok := w.Parts[0].(*syntax.DblQuoted); ok {
		return len(q.Parts) == 1 && spreadParam(q.Parts[0])
	}
	return spreadParam(w.Parts[0])
}

func heredocText(c *syntax.CmdSubst) (string, bool) {
	if c.Backquotes || c.TempFile || c.ReplyVar || len(c.Stmts) != 1 || len(c.Last) != 0 {
		return "", false
	}
	s := c.Stmts[0]
	if len(s.Comments) != 0 || s.Semicolon.IsValid() || s.Negated || s.Background || s.Coprocess || s.Disown || len(s.Redirs) != 1 {
		return "", false
	}
	call, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) != 0 || len(call.Args) != 1 {
		return "", false
	}
	if name, ok := plainLiteral(call.Args[0]); !ok || name != "cat" {
		return "", false
	}
	r := s.Redirs[0]
	if r.Op != syntax.Hdoc || r.N != nil || !quotedDelimiter(r.Word) {
		return "", false
	}
	var b strings.Builder
	if r.Hdoc != nil {
		for _, part := range r.Hdoc.Parts {
			lit, ok := part.(*syntax.Lit)
			if !ok {
				return "", false
			}
			b.WriteString(lit.Value)
		}
	}
	return strings.TrimRight(b.String(), "\n"), true
}

func quotedDelimiter(w *syntax.Word) bool {
	if w == nil {
		return false
	}
	quoted := false
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.SglQuoted:
			if p.Dollar {
				return false
			}
			quoted = true
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				if _, ok := inner.(*syntax.Lit); !ok {
					return false
				}
			}
			quoted = true
		case *syntax.Lit:
		default:
			return false
		}
	}
	return quoted
}
