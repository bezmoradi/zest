package shellparse

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	unknownPart = "\x01"
	substituted = "$_"
	nullDevice  = "/dev/null"
)

var (
	shownInputs   = []syntax.RedirOperator{syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc}
	nameTakers    = []string{"xargs", "parallel", "read", "mapfile", "readarray", "tee"}
	evaluators    = []string{"declare", "export", "getopts", "let", "local", "mapfile", "read", "readarray", "readonly", "set", "typeset", "unset"}
	namesVariable = []string{"[", "test", "printf"}
	runShellText  = []string{"bash", "sh", "zsh", "dash", "ksh"}
	scriptOption  = regexp.MustCompile(`^-[a-zA-Z]*c`)
	encodedLetter = regexp.MustCompile(`\\(x(24|28|60)|0?(44|50)|140|[uU]0*(24|28|60))`)
)

func (w *walker) capturing(captured bool, read func()) {
	outer := w.captured
	w.captured = outer || captured
	read()
	w.captured = outer
}

func (w *walker) savesOutput(s *syntax.Stmt) bool {
	return slices.ContainsFunc(s.Redirs, func(r *syntax.Redirect) bool { return writesFile(r) && w.value(r.Word) != nullDevice })
}

func (w *walker) takesNames(s *syntax.Stmt) bool {
	call, ok := s.Cmd.(*syntax.CallExpr)
	return !ok || w.savesOutput(s) || slices.ContainsFunc(call.Args, func(arg *syntax.Word) bool { return slices.Contains(nameTakers, domain.ProgramKey(w.value(arg))) })
}

func (w *walker) notesArguments(words []string, args []*syntax.Word) {
	name := domain.ProgramKey(words[0])
	shell := slices.Contains(runShellText, name)
	evaluates := slices.Contains(evaluators, name) || slices.Contains(namesVariable, name) && slices.Contains(words, "-v")
	hands := shell || evaluates || w.captured && slices.Contains(printers, name) || len(w.functions.Of(words[0])) > 0
	for i, arg := range args[1:] {
		variable, assigns := domain.AssignedName(words[i+1])
		if (hands || assigns) && (!shell || !scriptOption.MatchString(words[i])) && w.notesText(arg) {
			w.evaluating = w.evaluating || evaluates || variable == tracePrompt
		}
	}
}

func (w *walker) evaluates(node syntax.Node) {
	w.evaluating = true
	w.notesText(node)
}

func (w *walker) notesText(node syntax.Node) bool {
	found := false
	syntax.Walk(node, func(n syntax.Node) bool {
		if found || !w.effort.Spend(1) {
			return false
		}
		switch x := n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return false
		case *syntax.Word:
			found = w.holdsShellText(x)
		}
		return true
	})
	w.holdsText = w.holdsText || found
	return found
}

func (w *walker) holdsShellText(word *syntax.Word) bool {
	var b strings.Builder
	param := func(p *syntax.ParamExp) {
		text, known := w.paramText(p)
		if !known {
			text = unknownPart
		}
		b.WriteString(text)
	}
	for _, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, false))
		case *syntax.SglQuoted:
			if p.Dollar && encodedLetter.MatchString(p.Value) {
				return true
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				switch q := inner.(type) {
				case *syntax.Lit:
					b.WriteString(unescape(q.Value, true))
				case *syntax.ParamExp:
					param(q)
				default:
					b.WriteString(unknownPart)
				}
			}
		case *syntax.ParamExp:
			param(p)
		default:
			b.WriteString(unknownPart)
		}
	}
	return strings.Contains(b.String(), "$(") || strings.Contains(b.String(), "`") || strings.Contains(b.String(), "${ ")
}

func (w *walker) notesSource(node syntax.Node) {
	w.notesText(node)
	var b strings.Builder
	from := int(node.Pos().Offset())
	syntax.Walk(node, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			b.WriteString(w.text[from:n.Pos().Offset()] + substituted)
			from = int(n.End().Offset())
			return false
		}
		return w.effort.Spend(1)
	})
	b.WriteString(w.text[from:node.End().Offset()])
	w.sources = append(w.sources, b.String())
}
