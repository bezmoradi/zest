package shellparse

import (
	"maps"
	"os"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	anyVariable = ""
	nameMark    = "\x00"

	standardError = "2"
	returnSignal  = "RETURN"
	tracePrompt   = "PS4"

	unquoted     = " "
	quotingBytes = `'"\#`
	wordEnds     = " \t\n;&|)"
)

type setting struct {
	text string
	at   uint
}

type tempSetting struct {
	by   setting
	file domain.TempFile
}

func (w *walker) change(name string) {
	w.values.Change(name)
	w.spoil(name)
	w.forgets(name)
}

func (w *walker) spoil(name string) {
	if domain.Unread(name) {
		name = anyVariable
	}
	if !w.spoiled[name] {
		w.spoiled[name] = true
		w.learned = w.learned || len(w.temps)+len(w.plain) > 0 || w.readsTemp
	}
}

func (w *walker) steady(name string) bool {
	return !w.spoiled[name] && !w.spoiled[anyVariable]
}

func (w *walker) doubts() {
	w.spoil(anyVariable)
	w.values.ChangeUnnamed()
}

func (w *walker) setsTemp(a *syntax.Assign, keeps bool) bool {
	name := a.Name.Value
	if !keeps || domain.SetByShell(name) || a.Naked || a.Append || a.Index != nil || a.Value == nil {
		return false
	}
	if _, plain := w.plain[name]; plain {
		return false
	}
	file, ok := w.makesTemp(a.Value)
	if known, set := w.temps[name]; !ok || set && known.by != w.settingOf(a) {
		return false
	}
	w.learned = w.learned || w.temps[name].by == (setting{})
	w.temps[name] = tempSetting{by: w.settingOf(a), file: file}
	w.makeCertain(name)
	return true
}

func (w *walker) makeCertain(name string) {
	if !strings.Contains(w.certain, marked(name)) && w.effort.Spend(1+len(w.certain)/bytesPerStep) {
		w.certain += marked(name)
	}
}

func (w *walker) makesTemp(value *syntax.Word) (domain.TempFile, bool) {
	parts := value.Parts
	if len(parts) == 1 {
		if quoted, ok := parts[0].(*syntax.DblQuoted); ok && !quoted.Dollar {
			parts = quoted.Parts
		}
	}
	if len(parts) != 1 {
		return domain.TempFile{}, false
	}
	output, ok := parts[0].(*syntax.CmdSubst)
	if !ok || output.TempFile || output.ReplyVar || len(output.Stmts) != 1 {
		return domain.TempFile{}, false
	}
	return w.tempFrom(output.Stmts[0])
}

func (w *walker) tempFrom(stmt *syntax.Stmt) (domain.TempFile, bool) {
	if stmt.Negated || stmt.Background || stmt.Coprocess || slices.ContainsFunc(stmt.Redirs, func(r *syntax.Redirect) bool { return !w.hidesErrors(r) }) {
		return domain.TempFile{}, false
	}
	if either, ok := stmt.Cmd.(*syntax.BinaryCmd); ok && either.Op == syntax.OrStmt {
		first, one := w.tempFrom(either.X)
		second, other := w.tempFrom(either.Y)
		return first.Or(second), one && other
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) > 0 {
		return domain.TempFile{}, false
	}
	words := w.words(call)
	if !domain.MakesTempFile(words) || len(w.bodiesOf(words[0])) > 0 {
		return domain.TempFile{}, false
	}
	file, ok := domain.ReadTempFile(words)
	return file, ok && (!w.place.AfterCd || !file.Relative())
}

func (w *walker) hidesErrors(r *syntax.Redirect) bool {
	return r.Op == syntax.RdrOut && r.N != nil && r.N.Value == standardError && w.value(r.Word) == os.DevNull
}

func (w *walker) ownTemp(word *syntax.Word) (domain.TempFile, bool) {
	if len(word.Parts) == 0 {
		return domain.TempFile{}, false
	}
	quoted, ok := word.Parts[0].(*syntax.DblQuoted)
	if !ok || quoted.Dollar || len(quoted.Parts) == 0 {
		return domain.TempFile{}, false
	}
	p, ok := quoted.Parts[0].(*syntax.ParamExp)
	if !ok || p.Param == nil || !plainParam(w.written(p), p.Param.Value) || !w.isTemp(p.Param.Value) {
		return domain.TempFile{}, false
	}
	var below strings.Builder
	for _, part := range slices.Concat(quoted.Parts[1:], word.Parts[1:]) {
		text, ok := part.(*syntax.Lit)
		if !ok {
			return domain.TempFile{}, false
		}
		below.WriteString(text.Value)
	}
	file, ok := w.temps[p.Param.Value].file.Reaches(below.String())
	file.Name = p.Param.Value
	return file, ok
}

func (w *walker) fills(call domain.Call) {
	if len(w.temps) == 0 {
		return
	}
	words, reached := call.Words, domain.Reach(w.effort, call)
	moves := domain.Moves(reached, words)
	for _, name := range slices.Sorted(maps.Keys(w.temps)) {
		for _, move := range moves {
			if !w.filled[name] && (move.Lost && domain.RelativePath(move.Into) || w.reaches(move.Into, name)) && slices.ContainsFunc(move.From, func(source string) bool { return !w.alreadyTemp(source, name) }) {
				w.filled[name], w.learned = true, true
			}
		}
	}
	for _, script := range reached.Scripts {
		w.takesArguments(words)
		w.nested(script.Text, func(file *syntax.File) {
			syntax.Walk(file, func(n syntax.Node) bool {
				if call, ok := n.(*syntax.CallExpr); ok && len(call.Args) > 0 {
					words, args := w.callWords(call.Args)
					w.fills(domain.Call{Words: words, Settled: w.settledIn(words, args)})
				}
				return w.effort.Spend(1)
			})
		})
	}
}

func (w *walker) reaches(place, name string) bool {
	return w.leadsInto(place, name, map[string]bool{}) || w.entered[name] && domain.RelativePath(place)
}

func (w *walker) enters(target string) {
	for _, name := range slices.Sorted(maps.Keys(w.temps)) {
		if !w.entered[name] && w.leadsInto(target, name, map[string]bool{}) {
			w.entered = maps.Clone(w.entered)
			w.entered[name] = true
		}
	}
}

func (w *walker) leadsInto(place, name string, seen map[string]bool) bool {
	if seen[name] || !w.effort.Spend(1+len(place)/bytesPerStep) {
		return false
	}
	seen[name] = true
	return domain.NamesVariable(place, name) || slices.ContainsFunc(w.takers[name], func(taker string) bool { return w.leadsInto(place, taker, seen) })
}

func (w *walker) alreadyTemp(source, name string) bool {
	if w.entered[name] && domain.RelativePath(source) {
		return true
	}
	from, ok := domain.BelowVariable(source)
	return ok && (from == name || w.isTemp(from))
}

func (w *walker) isTemp(name string) bool {
	if _, made := w.temps[name]; !made || !strings.Contains(w.certain, marked(name)) || w.filled[name] || !w.steady(name) {
		return false
	}
	return !w.values.Changes(domain.TempPlaces...)
}

func (w *walker) everyTemp() string {
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(w.temps)) {
		out.WriteString(marked(name))
	}
	for _, name := range slices.Sorted(maps.Keys(w.plain)) {
		out.WriteString(marked(name))
	}
	return out.String()
}

func (w *walker) forget(name string) {
	w.keepCertain(strings.ReplaceAll(w.certain, marked(name), ""))
}

func (w *walker) outlives(signals []string) string {
	certain := w.certain
	if len(signals) == 1 && signals[0] == returnSignal && !w.keepsTraps {
		return certain
	}
	for name := range w.locals {
		certain = strings.ReplaceAll(certain, marked(name), "")
	}
	return certain
}

func (w *walker) assignLocal(a *syntax.Assign, declares bool) {
	w.substitutions(a)
	name := a.Name.Value
	w.forget(name)
	if !w.locals[name] {
		w.locals[name] = true
		w.learned = w.learned || len(w.temps)+len(w.plain) > 0
	}
	if !a.Naked && !w.setsTemp(a, declares) {
		w.spoil(name)
	}
	w.gives(a, false)
}

func (w *walker) settingOf(a *syntax.Assign) setting {
	if w.locals[a.Name.Value] {
		return setting{text: w.written(a)}
	}
	return setting{text: w.written(a), at: a.Pos().Offset()}
}

func (w *walker) pinned(word *syntax.Word) (text, certain string, ok bool) {
	if len(word.Parts) != 1 {
		return "", "", false
	}
	quoted, ok := word.Parts[0].(*syntax.DblQuoted)
	if !ok || quoted.Dollar {
		return "", "", false
	}
	var b strings.Builder
	opened, quotes := "", false
	for i, part := range quoted.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			literal := unescape(p.Value, true)
			if opened == unquoted {
				end := strings.IndexAny(literal+unquoted, wordEnds)
				if !domain.UnsplitName(literal[:end]) {
					return "", "", false
				}
				b.WriteString(literal[:end] + `"`)
				literal, opened = literal[end:], ""
			}
			if opened != "" {
				below, rest, closed := strings.Cut(literal, opened)
				if !closed || strings.ContainsAny(below, "$`\"'\\") {
					return "", "", false
				}
				b.WriteString(below + `"`)
				literal, opened = rest, ""
			}
			if i+1 < len(quoted.Parts) {
				switch {
				case strings.HasSuffix(literal, "'"), strings.HasSuffix(literal, `"`):
					opened = literal[len(literal)-1:]
					literal = literal[:len(literal)-1]
				case strings.HasSuffix(literal, unquoted) && !quotes && !strings.ContainsAny(literal, quotingBytes):
					opened = unquoted
				default:
					return "", "", false
				}
				quotes = quotes || strings.ContainsAny(literal, quotingBytes)
				literal += `"`
			}
			if strings.ContainsAny(literal, "$`") {
				return "", "", false
			}
			b.WriteString(literal)
		case *syntax.ParamExp:
			if opened == "" || p.Param == nil || !plainParam(w.written(p), p.Param.Value) || !w.isTemp(p.Param.Value) || opened == unquoted && !w.neverSplits(p.Param.Value) {
				return "", "", false
			}
			b.WriteString("${" + p.Param.Value + "}")
			certain += marked(p.Param.Value)
		default:
			return "", "", false
		}
	}
	if opened == unquoted {
		b.WriteString(`"`)
		opened = ""
	}
	return b.String(), certain, opened == ""
}

func (w *walker) neverSplits(name string) bool {
	return w.wholeTemps && w.temps[name].file.Whole
}

func (w *walker) pinTrap(own []string, args []*syntax.Word) {
	w.pins = ""
	if own[0] != "trap" {
		return
	}
	at := 1
	if len(own) > 2 && own[1] == "--" {
		at++
	}
	if len(own) <= at || !domain.Unread(own[at]) {
		return
	}
	if text, certain, ok := w.pinned(args[len(args)-len(own)+at]); ok {
		own[at], w.pins = text, certain
	}
}

func (w *walker) keepCertain(certain string) {
	w.certain, w.onSuccess = certain, certain
}

func marked(name string) string {
	return nameMark + name + nameMark
}

func coprocName(c *syntax.CoprocClause) string {
	if c.Name == nil || len(c.Name.Parts) != 1 {
		return coprocDefault
	}
	name, ok := c.Name.Parts[0].(*syntax.Lit)
	if !ok {
		return coprocDefault
	}
	return name.Value
}
