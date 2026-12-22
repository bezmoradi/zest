package shellparse

import (
	"slices"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (w *walker) anyReads(list []*syntax.Stmt) bool {
	return slices.ContainsFunc(list, w.stmtReads)
}

func (w *walker) stmtReads(s *syntax.Stmt) bool {
	if !w.effort.Spend(1) {
		return true
	}
	hasOwn := false
	for _, r := range s.Redirs {
		if w.substitutionReads(r) {
			return true
		}
		hasOwn = hasOwn || w.givesInput(r)
	}
	if s.Cmd == nil {
		return len(s.Redirs) > 0 && !hasOwn
	}
	if call, ok := s.Cmd.(*syntax.CallExpr); ok {
		return w.substitutionReads(call) || !hasOwn && w.callReads(call)
	}
	return !hasOwn && w.commandReads(s.Cmd)
}

func (w *walker) givesInput(r *syntax.Redirect) bool {
	if r.N != nil && r.N.Value != standardIn {
		return false
	}
	switch r.Op {
	case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
		return true
	case syntax.RdrIn:
		return fromProcess(r.Word) || !domain.NamesInput(w.value(r.Word))
	}
	return false
}

func (w *walker) commandReads(cmd syntax.Command) bool {
	switch c := cmd.(type) {
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			return w.stmtReads(stages(c)[0])
		}
		return w.stmtReads(c.X) || w.stmtReads(c.Y)
	case *syntax.Block:
		return w.anyReads(c.Stmts)
	case *syntax.Subshell:
		return w.anyReads(c.Stmts)
	case *syntax.IfClause:
		for clause := c; clause != nil; clause = clause.Else {
			if w.anyReads(clause.Cond) || w.anyReads(clause.Then) {
				return true
			}
		}
		return false
	case *syntax.WhileClause:
		return w.anyReads(c.Cond) || w.anyReads(c.Do)
	case *syntax.ForClause:
		return w.substitutionReads(c.Loop) || w.anyReads(c.Do)
	case *syntax.CaseClause:
		return w.substitutionReads(c.Word) || slices.ContainsFunc(c.Items, func(item *syntax.CaseItem) bool { return w.anyReads(item.Stmts) })
	case *syntax.TimeClause:
		return c.Stmt != nil && w.stmtReads(c.Stmt)
	case *syntax.FuncDecl:
		return false
	case *syntax.CoprocClause:
		return true
	}
	return w.substitutionReads(cmd)
}

func (w *walker) substitutionReads(node syntax.Node) bool {
	reads := false
	syntax.Walk(node, func(n syntax.Node) bool {
		if !w.effort.Spend(1) {
			reads = true
		}
		switch x := n.(type) {
		case *syntax.CmdSubst:
			known, read := w.readers[x]
			if !read {
				known = w.anyReads(x.Stmts)
				w.readers[x] = known
			}
			reads = reads || known
			return false
		case *syntax.ProcSubst:
			reads = reads || w.anyReads(x.Stmts)
			return false
		}
		return !reads
	})
	return reads
}

func (w *walker) callReads(c *syntax.CallExpr) bool {
	if len(c.Args) == 0 {
		return false
	}
	words := w.words(c)
	if slices.ContainsFunc(w.bodiesOf(words[0]), w.textReads) {
		return true
	}
	if _, always := w.functions.Find(words[0]); always {
		return false
	}
	reached := domain.Reach(w.effort, domain.Call{Words: words})
	return slices.ContainsFunc(reached.Commands, domain.ReadsInput) || slices.ContainsFunc(reached.Scripts, func(s domain.Script) bool { return s.Unread || w.textReads(s.Text) })
}

func (w *walker) textReads(text string) bool {
	if w.reading[text] {
		return false
	}
	reads := true
	w.reading[text] = true
	w.within(text, func(file *syntax.File) { reads = w.anyReads(file.Stmts) })
	delete(w.reading, text)
	return reads
}
