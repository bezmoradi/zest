package shellparse

import (
	"path/filepath"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const exitSignal = "EXIT"

var (
	trapWords   = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])trap(?:[^A-Za-z0-9_]|$)`)
	folderWords = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])(?:cd|chdir|pushd|popd|eval|source|alias|enable|coproc)(?:[^A-Za-z0-9_]|$)`)
)

func (w *walker) startFolder(file *syntax.File) (folder string, exitTrap bool) {
	if w.script.AfterCd || len(file.Stmts) != 1 {
		return "", false
	}
	first, traps := file.Stmts[0], 0
	for {
		list, ok := first.Cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		if list.Op != syntax.AndStmt || first.Background || first.Negated {
			return "", false
		}
		if setsExitTrap(list.Y) {
			traps++
		}
		first = list.X
	}
	call, ok := first.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) != 2 || len(call.Assigns) > 0 || len(first.Redirs) > 0 || first.Negated || first.Background {
		return "", false
	}
	folder, literal := wordText(call.Args[1])
	folder = strings.TrimSuffix(folder, "/")
	if call.Args[0].Lit() != "cd" || !literal || !filepath.IsAbs(folder) || filepath.Clean(folder) != folder || traps > 1 {
		return "", false
	}
	rest := strings.ReplaceAll(w.bare, folder, "")
	if len(folderWords.FindAllStringIndex(rest, 2)) != 1 || len(trapWords.FindAllStringIndex(rest, 2)) != traps {
		return "", false
	}
	return folder, traps == 1
}

func setsExitTrap(s *syntax.Stmt) bool {
	call, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) != 3 || len(call.Assigns) > 0 || len(s.Redirs) > 0 || s.Background || s.Negated {
		return false
	}
	_, literal := wordText(call.Args[1])
	return literal && call.Args[0].Lit() == "trap" && call.Args[2].Lit() == exitSignal
}
