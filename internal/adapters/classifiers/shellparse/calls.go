package shellparse

import (
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	homeVariable = "HOME"
	maxFolders   = 64
)

var folderChanges = []string{"cd", "pushd", "popd"}

type walker struct {
	text      string
	root      string
	home      string
	homeKnown bool
	afterCd   bool
	pipes     int
	calls     []domain.Call
	writes    []domain.Write
	folders   []string
	fetched   map[string]bool

	tooManyFolders bool
}

func (w *walker) stmts(list []*syntax.Stmt, pipe int, stdin domain.Input) {
	for _, s := range list {
		w.stmt(s, pipe, stdin)
	}
}

func (w *walker) stmt(s *syntax.Stmt, pipe int, stdin domain.Input) {
	if s == nil {
		return
	}
	for _, r := range s.Redirs {
		w.substitutions(r)
		switch {
		case r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc:
			stdin = w.inlineInput(r.Hdoc)
		case r.Op == syntax.WordHdoc:
			stdin = w.inlineInput(r.Word)
		case r.Op == syntax.RdrIn && fromProcess(r.Word):
			stdin = domain.InputHidden
		case writesFile(r):
			w.writes = append(w.writes, domain.Write{Path: w.value(r.Word), AfterCd: w.afterCd})
		}
	}
	w.command(s.Cmd, pipe, stdin)
}

func (w *walker) inlineInput(text *syntax.Word) domain.Input {
	shown := domain.InputShown
	if text == nil {
		return shown
	}
	syntax.Walk(text, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			shown = domain.InputHidden
		case *syntax.ParamExp:
			if x.Param != nil && w.fetched[x.Param.Value] {
				shown = domain.InputHidden
			}
		}
		return shown == domain.InputShown
	})
	return shown
}

func (w *walker) downloads(node syntax.Node) bool {
	found := false
	syntax.Walk(node, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CallExpr:
			words := make([]string, len(x.Args))
			for i, arg := range x.Args {
				words[i] = w.value(arg)
			}
			found = found || domain.Downloads(words)
		case *syntax.ParamExp:
			found = found || x.Param != nil && w.fetched[x.Param.Value]
		}
		return !found
	})
	return found
}

func fromProcess(word *syntax.Word) bool {
	return word != nil && slices.ContainsFunc(word.Parts, func(part syntax.WordPart) bool {
		_, ok := part.(*syntax.ProcSubst)
		return ok
	})
}

func (w *walker) command(cmd syntax.Command, pipe int, stdin domain.Input) {
	switch c := cmd.(type) {
	case nil:
	case *syntax.CallExpr:
		w.call(c, pipe, stdin)
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			w.pipes++
			id := w.pipes
			for _, stage := range stages(c) {
				w.stmt(stage, id, stdin)
				stdin = domain.InputHidden
			}
			return
		}
		w.stmt(c.X, pipe, stdin)
		w.stmt(c.Y, pipe, stdin)
	case *syntax.Block:
		w.stmts(c.Stmts, pipe, stdin)
	case *syntax.Subshell:
		w.stmts(c.Stmts, pipe, stdin)
	case *syntax.IfClause:
		for clause := c; clause != nil; clause = clause.Else {
			w.stmts(clause.Cond, pipe, stdin)
			w.stmts(clause.Then, pipe, stdin)
		}
	case *syntax.WhileClause:
		w.stmts(c.Cond, pipe, stdin)
		w.stmts(c.Do, pipe, stdin)
	case *syntax.ForClause:
		w.substitutions(c.Loop)
		w.stmts(c.Do, pipe, stdin)
	case *syntax.CaseClause:
		w.substitutions(c.Word)
		for _, item := range c.Items {
			for _, pattern := range item.Patterns {
				w.substitutions(pattern)
			}
			w.stmts(item.Stmts, pipe, stdin)
		}
	case *syntax.FuncDecl:
		w.stmt(c.Body, pipe, stdin)
	case *syntax.TimeClause:
		w.stmt(c.Stmt, pipe, stdin)
	case *syntax.CoprocClause:
		w.stmt(c.Stmt, pipe, stdin)
	case *syntax.DeclClause:
		for _, a := range append(c.Assigns, c.Args...) {
			w.assign(a)
		}
	default:
		w.substitutions(c)
	}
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

func (w *walker) assign(a *syntax.Assign) {
	w.substitutions(a)
	if a.Name == nil {
		return
	}
	if a.Name.Value == homeVariable {
		w.homeKnown = false
	}
	if !a.Naked {
		w.fetched[a.Name.Value] = a.Append && w.fetched[a.Name.Value] || w.downloads(a)
	}
}

func (w *walker) call(c *syntax.CallExpr, pipe int, stdin domain.Input) {
	for _, a := range c.Assigns {
		w.assign(a)
	}
	for _, arg := range c.Args {
		w.substitutions(arg)
	}
	if len(c.Args) == 0 {
		return
	}
	words := make([]string, len(c.Args))
	var downloaded []string
	for i, arg := range c.Args {
		words[i] = w.value(arg)
		if w.downloads(arg) {
			downloaded = append(downloaded, words[i])
		}
	}
	w.calls = append(w.calls, domain.Call{Words: words, AfterCd: w.afterCd, Pipe: pipe, Stdin: stdin, Downloaded: downloaded})
	w.changesFolder(words)
}

func (w *walker) changesFolder(words []string) {
	if name := domain.ProgramKey(domain.Written(words[0])); (name == "builtin" || name == "command") && len(words) > 1 {
		words = words[1:]
	}
	name := domain.ProgramKey(domain.Written(words[0]))
	if !slices.Contains(folderChanges, name) {
		return
	}
	w.afterCd = true
	if name == "popd" {
		return
	}
	target := ""
	for _, word := range words[1:] {
		if !strings.HasPrefix(word, "-") || word == "-" {
			target = word
			break
		}
	}
	switch {
	case target == "" && w.homeKnown:
		w.folders = append(w.folders, w.home)
	case target == "" || target == "-" || domain.Unread(target):
	case filepath.IsAbs(target):
		w.folders = append(w.folders, filepath.Clean(target))
	default:
		for _, base := range append([]string{w.root}, w.folders...) {
			if folder := filepath.Join(base, target); !slices.Contains(w.folders, folder) {
				w.folders = append(w.folders, folder)
			}
		}
		w.tooManyFolders = w.tooManyFolders || len(w.folders) > maxFolders
	}
}

func (w *walker) substitutions(node syntax.Node) {
	if node == nil {
		return
	}
	syntax.Walk(node, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst:
			w.stmts(x.Stmts, 0, domain.InputNone)
			return false
		case *syntax.ProcSubst:
			w.stmts(x.Stmts, 0, domain.InputNone)
			return false
		}
		return true
	})
}

func (w *walker) value(word *syntax.Word) string {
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
