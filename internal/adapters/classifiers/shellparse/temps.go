package shellparse

import (
	"maps"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	anyVariable = ""
	nameMark    = "\x00"
)

type tempSetting struct {
	by   *syntax.Assign
	file domain.TempFile
}

func (w *walker) change(name string) {
	w.values.Change(name)
	w.spoil(name)
}

func (w *walker) spoil(name string) {
	if domain.Unread(name) {
		name = anyVariable
	}
	if !w.spoiled[name] {
		w.spoiled[name] = true
		w.learned = w.learned || len(w.temps) > 0
	}
}

func (w *walker) setsTemp(a *syntax.Assign, keeps bool) bool {
	name := a.Name.Value
	if !keeps || a.Naked || a.Append || a.Index != nil || a.Value == nil {
		return false
	}
	file, ok := w.makesTemp(a.Value)
	if known, set := w.temps[name]; !ok || set && known.by != a {
		return false
	}
	w.learned = w.learned || w.temps[name].by == nil
	w.temps[name] = tempSetting{by: a, file: file}
	if !strings.Contains(w.certain, marked(name)) && w.effort.Spend(1+len(w.certain)/bytesPerStep) {
		w.certain += marked(name)
	}
	return true
}

func (w *walker) makesTemp(value *syntax.Word) (domain.TempFile, bool) {
	call := onlyCall(value)
	if call == nil || len(call.Assigns) > 0 {
		return domain.TempFile{}, false
	}
	words := w.words(call)
	if !domain.MakesTempFile(words) || len(w.bodiesOf(words[0])) > 0 {
		return domain.TempFile{}, false
	}
	file, ok := domain.ReadTempFile(words)
	return file, ok && (!w.place.AfterCd || !file.Relative())
}

func onlyCall(value *syntax.Word) *syntax.CallExpr {
	parts := value.Parts
	if len(parts) == 1 {
		if quoted, ok := parts[0].(*syntax.DblQuoted); ok && !quoted.Dollar {
			parts = quoted.Parts
		}
	}
	if len(parts) != 1 {
		return nil
	}
	output, ok := parts[0].(*syntax.CmdSubst)
	if !ok || output.TempFile || output.ReplyVar || len(output.Stmts) != 1 {
		return nil
	}
	stmt := output.Stmts[0]
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || stmt.Negated || stmt.Background || stmt.Coprocess || len(stmt.Redirs) > 0 {
		return nil
	}
	return call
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
	return file, ok && (!w.links || !file.Deep())
}

func (w *walker) fills(words []string) {
	if len(w.temps) == 0 {
		return
	}
	for _, move := range domain.Moves(w.effort, words) {
		for _, name := range slices.Sorted(maps.Keys(w.temps)) {
			if w.filled[name] || !w.leadsInto(move.Into, name, map[string]bool{}) {
				continue
			}
			if slices.ContainsFunc(move.From, func(source string) bool { return !w.alreadyTemp(source, name) }) {
				w.filled[name], w.learned = true, true
			}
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
	from, ok := domain.BelowVariable(source)
	return ok && (from == name || w.isTemp(from))
}

func (w *walker) isTemp(name string) bool {
	if !strings.Contains(w.certain, marked(name)) || w.filled[name] || w.spoiled[name] || w.spoiled[anyVariable] {
		return false
	}
	return !w.values.Changes(domain.TempPlaces...)
}

func (w *walker) everyTemp() string {
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(w.temps)) {
		out.WriteString(marked(name))
	}
	return out.String()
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
