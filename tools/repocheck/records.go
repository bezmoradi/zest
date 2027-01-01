package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"unicode"
)

const (
	choiceCall  = "choiceOf"
	localRecord = "way"
	replaceCall = "ReplaceAll"
	warningSign = "! "
)

var (
	recordTypes = []string{"Changes", "Record", "Report", "ReportGroup", "Value"}
	recordTexts = []string{"About", "After", "Closing", "Group", "GroupNote", "Name", "Note", "Title", "Warning"}
)

func isRecordType(kind ast.Expr) bool {
	for {
		list, ok := kind.(*ast.ArrayType)
		if !ok {
			break
		}
		kind = list.Elt
	}
	switch kind := kind.(type) {
	case *ast.SelectorExpr:
		return slices.Contains(recordTypes, kind.Sel.Name)
	case *ast.Ident:
		return kind.Name == localRecord
	}
	return false
}

func recordMakers(files map[string]*ast.File) []string {
	var makers []string
	for _, file := range files {
		for _, declared := range file.Decls {
			made, ok := declared.(*ast.FuncDecl)
			if ok && made.Type.Results != nil && isRecordType(made.Type.Results.List[0].Type) {
				makers = append(makers, made.Name.Name)
			}
		}
	}
	return makers
}

func signIn(text string) (rune, bool) {
	if strings.HasPrefix(text, warningSign) {
		return '!', true
	}
	for _, letter := range text {
		if unicode.IsControl(letter) || letter > unicode.MaxASCII && unicode.IsSymbol(letter) {
			return letter, true
		}
	}
	return 0, false
}

func signsInRecords(file *ast.File, read adapterTypes, makers []string, at func(token.Pos) string) []string {
	var problems []string
	given, followed := givenIn(file, read), map[types.Object]bool{}
	var check func(inside ast.Node)
	check = func(inside ast.Node) {
		ast.Inspect(inside, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && calledName(call) == replaceCall && len(call.Args) == 3 {
				check(call.Args[0])
				check(call.Args[2])
				return false
			}
			text, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			if name, ok := text.(*ast.Ident); ok {
				if object := read.info.Uses[name]; object != nil && !followed[object] {
					followed[object] = true
					for _, value := range given.values[object] {
						check(value)
					}
				}
			}
			value := read.info.Types[text].Value
			if value == nil || value.Kind() != constant.String {
				return true
			}
			if sign, found := signIn(constant.StringVal(value)); found {
				problems = append(problems, fmt.Sprintf("%s: a record holds only words, not %q: a mark, a color or an escape in it is drawn where the screen can't know of it", at(text.Pos()), sign))
			}
			return false
		})
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if isRecordType(n.Type) {
				check(n)
				return false
			}
		case *ast.CallExpr:
			if slices.Contains(makers, calledName(n)) {
				check(n)
				return false
			}
			if calledName(n) == choiceCall && len(n.Args) > 0 {
				for _, shown := range n.Args[1:] {
					check(shown)
				}
				return false
			}
		case *ast.AssignStmt:
			for i, to := range n.Lhs {
				field, ok := to.(*ast.SelectorExpr)
				if ok && len(n.Rhs) == len(n.Lhs) && slices.Contains(recordTexts, field.Sel.Name) {
					check(n.Rhs[i])
				}
			}
		}
		return true
	})
	return problems
}
