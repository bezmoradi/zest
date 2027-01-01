package shellparse

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type plainSetting struct {
	by    setting
	value string
}

func (w *walker) filledIn(word *syntax.Word, valueOf func(name string) (string, bool)) (string, bool) {
	if expandsBraces(word) {
		return "", false
	}
	var b strings.Builder
	variables := 0
	fill := func(p *syntax.ParamExp, quoted bool) bool {
		if p.Param == nil || !plainParam(w.written(p), p.Param.Value) {
			return false
		}
		value, known := valueOf(p.Param.Value)
		if !known || domain.Unread(value) || !quoted && (value == "" || !domain.UnsplitName(value) || !w.steady(fieldSeparators)) {
			return false
		}
		variables++
		b.WriteString(value)
		return true
	}
	for i, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if i == 0 && strings.HasPrefix(p.Value, "~") || domain.BraceExpands(p.Value) {
				return "", false
			}
			b.WriteString(unescape(p.Value, false))
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			if p.Dollar {
				return "", false
			}
			for _, inner := range p.Parts {
				switch q := inner.(type) {
				case *syntax.Lit:
					b.WriteString(unescape(q.Value, true))
				case *syntax.ParamExp:
					if !fill(q, true) {
						return "", false
					}
				default:
					return "", false
				}
			}
		case *syntax.ParamExp:
			if !fill(p, false) {
				return "", false
			}
		default:
			return "", false
		}
	}
	return b.String(), variables > 0
}

func (w *walker) seeks(file *syntax.File) {
	if w.script.Depth > 0 {
		return
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok && len(call.Args) > 0 {
			args := call.Args
			if program, literal := wordText(args[0]); literal && !domain.RunsNext(program) && program != waitCommand {
				return w.effort.Spend(1)
			}
			for _, arg := range args {
				w.filledIn(arg, func(name string) (string, bool) {
					w.sought[name] = true
					return "/", true
				})
			}
		}
		return w.effort.Spend(1)
	})
}

func (w *walker) setsPlain(a *syntax.Assign, keeps bool) bool {
	name := a.Name.Value
	if !w.sought[name] || !keeps || a.Naked || a.Append || a.Index != nil || a.Value == nil || w.inBody > 0 || w.depth > w.script.Depth {
		return false
	}
	if domain.SetByShell(name) || slices.Contains([]string{fieldSeparators, temporaryFolder}, name) {
		return false
	}
	value, ok := w.plainText(a.Value)
	known, set := w.plain[name]
	if _, temp := w.temps[name]; !ok || temp || set && known != (plainSetting{by: w.settingOf(a), value: value}) {
		return false
	}
	w.learned = w.learned || !set
	w.plain[name] = plainSetting{by: w.settingOf(a), value: value}
	w.makeCertain(name)
	return true
}

func (w *walker) plainText(word *syntax.Word) (string, bool) {
	if slices.Contains(lastStarted, w.written(word)) {
		return domain.LastStarted, true
	}
	if _, literal := wordText(word); !literal || strings.Contains(strings.TrimPrefix(w.written(word), "~/"), "~") {
		return "", false
	}
	value := w.value(word)
	return value, !domain.Unread(value)
}

func (w *walker) settledText(word *syntax.Word) (string, bool) {
	return w.filledIn(word, func(name string) (string, bool) {
		setting, plain := w.plain[name]
		return setting.value, plain && strings.Contains(w.certain, marked(name)) && w.setOnce(name)
	})
}

func (w *walker) mayBeSettled(word *syntax.Word) bool {
	_, ok := w.filledIn(word, func(name string) (string, bool) { return "/", w.sought[name] && w.setOnce(name) })
	return ok
}

func (w *walker) callWords(args []*syntax.Word) (words []string, from []*syntax.Word) {
	words, from = w.spread(args)
	for {
		at := len(words) - len(shellWords(words))
		if !domain.Unread(words[at]) {
			return words, from
		}
		program, ok := w.settledText(from[at])
		if !ok || program == "" || strings.ContainsAny(program, domain.GlobChars) {
			return words, from
		}
		words[at] = program
	}
}

func (w *walker) settledIn(words []string, args []*syntax.Word) map[string]string {
	out := map[string]string{}
	for i, arg := range args {
		if !domain.Unread(words[i]) {
			continue
		}
		if value, ok := w.settledText(arg); ok {
			out[words[i]] = value
		}
	}
	return out
}

func (w *walker) reach(c *syntax.CallExpr) domain.Reached {
	words, args := w.callWords(c.Args)
	return domain.Reach(w.effort, domain.Call{Words: words, Settled: w.settledIn(words, args)})
}

func (w *walker) temporaryPath(word *syntax.Word) (string, bool) {
	if w.temporary == "" {
		return "", false
	}
	path, ok := w.filledIn(word, func(name string) (string, bool) {
		return w.temporary, name == temporaryFolder && w.onlyRead(name) && w.steady(name)
	})
	w.readsTemp = w.readsTemp || ok
	return strings.ReplaceAll(path, "//", "/"), ok
}
