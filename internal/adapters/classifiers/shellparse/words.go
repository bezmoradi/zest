package shellparse

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const homeVariable = "HOME"

func (w *walker) value(word *syntax.Word) string {
	text, known := w.expanded(word)
	switch {
	case !known:
		return domain.UnreadWord(w.written(word))
	case slices.ContainsFunc(w.script.Replaced, func(replaced string) bool { return strings.Contains(text, replaced) }):
		return domain.AddedWord(text)
	}
	return text
}

func (w *walker) expanded(word *syntax.Word) (text string, known bool) {
	split := syntax.Word{Parts: slices.Clone(word.Parts)}
	if syntax.SplitBraces(&split) {
		return "", false
	}
	var b strings.Builder
	for i, part := range word.Parts {
		text, known := w.partText(part, i == 0)
		if !known {
			return "", false
		}
		b.WriteString(text)
	}
	return b.String(), true
}

func (w *walker) partText(part syntax.WordPart, first bool) (text string, known bool) {
	switch p := part.(type) {
	case *syntax.Lit:
		if domain.BraceExpands(p.Value) {
			return "", false
		}
		if rest, tilde := strings.CutPrefix(unescape(p.Value, false), "~"); first && tilde && p.Value[0] == '~' {
			return w.home + rest, w.homeSet && (rest == "" || rest[0] == '/')
		}
		return unescape(p.Value, false), true
	case *syntax.SglQuoted:
		return p.Value, !p.Dollar
	case *syntax.DblQuoted:
		return w.quotedText(p)
	case *syntax.ParamExp:
		return w.home, w.namesHome(p) && !strings.ContainsAny(w.home, " \t\n"+domain.GlobChars)
	}
	return "", false
}

func (w *walker) quotedText(quoted *syntax.DblQuoted) (text string, known bool) {
	if quoted.Dollar {
		return "", false
	}
	var b strings.Builder
	for _, inner := range quoted.Parts {
		switch p := inner.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, true))
		case *syntax.ParamExp:
			if !w.namesHome(p) {
				return "", false
			}
			b.WriteString(w.home)
		default:
			return "", false
		}
	}
	return b.String(), true
}

func (w *walker) namesHome(p *syntax.ParamExp) bool {
	written := w.written(p)
	return w.homeSet && (written == "$"+homeVariable || written == "${"+homeVariable+"}")
}

func (w *walker) written(node syntax.Node) string {
	start, end := int(node.Pos().Offset()), int(node.End().Offset())
	if start < 0 || end > len(w.text) || start >= end {
		return ""
	}
	return w.text[start:end]
}
