package shellparse

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	echoFlags     = "neE"
	maxShownInput = 4096
)

var (
	printers     = []string{"echo", "printf"}
	printfBreaks = strings.NewReplacer(`\n`, "\n", `\0`, "\n", `\t`, "\t")
)

func (w *walker) printed(s *syntax.Stmt) domain.Input {
	if !w.effort.Spend(1) {
		return domain.Input{Given: true}
	}
	switch group := s.Cmd.(type) {
	case *syntax.BinaryCmd:
		if group.Op == syntax.Pipe || group.Op == syntax.PipeAll {
			return w.printed(group.Y)
		}
		return w.printedByAll([]*syntax.Stmt{group.X, group.Y})
	case *syntax.Block:
		return w.printedByAll(group.Stmts)
	case *syntax.Subshell:
		return w.printedByAll(group.Stmts)
	case *syntax.CallExpr:
		return domain.Input{Given: true, Text: w.printedByCall(s, group)}
	}
	return domain.Input{Given: true}
}

func (w *walker) printedByAll(stmts []*syntax.Stmt) domain.Input {
	out := domain.Input{Given: true}
	var texts []string
	for _, s := range stmts {
		one := w.printed(s)
		out.Partly = out.Partly || one.Partly || one.Text == ""
		if one.Text != "" {
			texts = append(texts, one.Text)
		}
	}
	out.Text = knownText(strings.Join(texts, "\n"))
	return out
}

func (w *walker) printedByCall(s *syntax.Stmt, call *syntax.CallExpr) string {
	if len(call.Args) == 0 {
		return ""
	}
	words := make([]string, len(call.Args))
	for i, arg := range call.Args {
		words[i] = w.value(arg)
	}
	switch {
	case words[0] == "cat" && len(s.Redirs) == 1 && (len(words) == 1 || len(words) == 2 && words[1] == "-"):
		input, _ := w.redirected(s.Redirs[0])
		return input.Text
	case !slices.Contains(printers, words[0]) || slices.ContainsFunc(words, domain.Unread):
		return ""
	}
	words = words[1:]
	if len(words) > 0 && (words[0] == "--" || len(words[0]) > 1 && words[0][0] == '-' && strings.Trim(words[0][1:], echoFlags) == "") {
		words = words[1:]
	}
	if text, ok := formatted(words); ok {
		return knownText(text)
	}
	return knownText(strings.ReplaceAll(strings.Join(words, " "), `\n`, "\n"))
}

func formatted(words []string) (string, bool) {
	if len(words) < 2 {
		return "", false
	}
	pieces := strings.Split(printfBreaks.Replace(words[0]), "%s")
	if len(pieces) < 2 || strings.TrimSpace(strings.Join(pieces, "")) != "" {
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
	return b.String(), true
}

func knownText(text string) string {
	if domain.Unread(text) || len(text) > maxShownInput {
		return ""
	}
	return text
}
