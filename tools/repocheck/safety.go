package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	safetyField  = "safety"
	safetyAsked  = "SaysHowFreely"
	contractRows = "standardReports"
	contractHide = "hideable"
	contractKept = "fixedRows"
)

type marked struct {
	function string
	literal  string
	least    int
}

var (
	safetyMarked = []marked{
		{"model.askKindsScreen", "listScreen", 1},
		{"model.forkConfirm", "Report", 1},
		{"model.permissionsScreen", "listScreen", 1},
		{"model.showStatus", "Record", 2},
		{"model.showUndoPlan", "Report", 1},
		{"settingListRows", "Record", 1},
	}
	safetyKeys = []string{"agent.autopilot", "permissions.autopilot_asks", "agent.read_only", "shell.runner"}
	safetyRead = []string{"model.commitScreen", "model.drawScreen", "model.reportItems", "settingsPanel.asksTrust", "table.draw"}
)

func functionsOf(files map[string]*ast.File) map[string]*ast.FuncDecl {
	functions := map[string]*ast.FuncDecl{}
	for _, file := range files {
		for _, declared := range file.Decls {
			if function, ok := declared.(*ast.FuncDecl); ok {
				functions[declaredName(function)] = function
			}
		}
	}
	return functions
}

func declaredName(function *ast.FuncDecl) string {
	if function.Recv == nil {
		return function.Name.Name
	}
	on := function.Recv.List[0].Type
	if pointer, ok := on.(*ast.StarExpr); ok {
		on = pointer.X
	}
	return lastName(on) + "." + function.Name.Name
}

func lastName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.ArrayType:
		return lastName(e.Elt)
	}
	return ""
}

func safetyKept(screens, contract map[string]*ast.File, at func(token.Pos) string) []string {
	functions := functionsOf(screens)
	var problems []string
	for _, want := range safetyMarked {
		function := functions[want.function]
		if function == nil {
			problems = append(problems, fmt.Sprintf("tools/repocheck/safety.go: %s has no %s any more: name what shows its rows now in safetyMarked", screensPackage, want.function))
			continue
		}
		literals := literalsOf(function.Body, want.literal)
		if len(literals) < want.least {
			problems = append(problems, fmt.Sprintf("%s: %s makes %d %s with a mark of safety and must make %d: what it shows says how freely Zest may act", at(function.Pos()), want.function, len(literals), want.literal, want.least))
		}
		for _, literal := range literals {
			if !setsSafety(literal) {
				problems = append(problems, fmt.Sprintf("%s: %s makes a %s without its mark of safety: a theme could change what says how freely Zest may act", at(literal.Pos()), want.function, want.literal))
			}
		}
	}
	for _, name := range safetyRead {
		if function := functions[name]; function == nil || !mentions(function, func(word string) bool { return strings.EqualFold(word, safetyField) }) {
			problems = append(problems, fmt.Sprintf("tools/repocheck/safety.go: %s doesn't read the mark of safety any more, so a theme would change what it draws", name))
		}
	}
	known := textsIn(screens)
	for _, key := range safetyKeys {
		if !known[key] {
			problems = append(problems, fmt.Sprintf("tools/repocheck/safety.go: %s has no setting %s any more: name its key now in safetyKeys", screensPackage, key))
		}
	}
	return append(problems, keptInContract(functionsOf(contract), at)...)
}

func textsIn(files map[string]*ast.File) map[string]bool {
	texts := map[string]bool{}
	for _, file := range files {
		maps.Copy(texts, textsOf(file))
	}
	return texts
}

func textsOf(inside ast.Node) map[string]bool {
	texts := map[string]bool{}
	ast.Inspect(inside, func(n ast.Node) bool {
		if literal, ok := n.(*ast.BasicLit); ok && literal.Kind == token.STRING {
			if text, err := strconv.Unquote(literal.Value); err == nil {
				texts[text] = true
			}
		}
		return true
	})
	return texts
}

func literalsOf(body *ast.BlockStmt, kind string) []*ast.CompositeLit {
	var literals []*ast.CompositeLit
	ast.Inspect(body, func(n ast.Node) bool {
		literal, ok := n.(*ast.CompositeLit)
		if !ok || literal.Type == nil || lastName(literal.Type) != kind {
			return true
		}
		if _, list := literal.Type.(*ast.ArrayType); !list {
			literals = append(literals, literal)
			return true
		}
		for _, element := range literal.Elts {
			if inner, ok := element.(*ast.CompositeLit); ok && inner.Type == nil {
				literals = append(literals, inner)
			}
		}
		return true
	})
	return literals
}

func setsSafety(literal *ast.CompositeLit) bool {
	return slices.ContainsFunc(literal.Elts, func(e ast.Expr) bool {
		pair, ok := e.(*ast.KeyValueExpr)
		if !ok || !strings.EqualFold(lastName(pair.Key), safetyField) {
			return false
		}
		call, asked := pair.Value.(*ast.CallExpr)
		return lastName(pair.Value) == "true" || asked && lastName(call.Fun) == safetyAsked
	})
}

func mentions(inside ast.Node, wanted func(word string) bool) bool {
	found := false
	ast.Inspect(inside, func(n ast.Node) bool {
		word, ok := n.(*ast.Ident)
		found = found || ok && wanted(word.Name)
		return !found
	})
	return found
}

func keptInContract(functions map[string]*ast.FuncDecl, at func(token.Pos) string) []string {
	kept, asked := functions[contractKept], functions[safetyAsked]
	if kept == nil || asked == nil || functions[contractRows] == nil || functions[contractHide] == nil {
		return []string{fmt.Sprintf("tools/repocheck/safety.go: %s lacks %s, %s, %s or %s, so nothing says which rows a theme can't change", contractPackage, contractKept, safetyAsked, contractRows, contractHide)}
	}
	var fixed, problems []string
	for _, row := range literalsOf(kept.Body, "fixedRow") {
		fixed = append(fixed, lastName(row.Elts[len(row.Elts)-1]))
	}
	for _, needed := range []string{"StatusCommands", "StatusEdits"} {
		if !slices.Contains(fixed, needed) {
			problems = append(problems, fmt.Sprintf("%s: %s leaves out %s, which says whether Zest asks first", at(kept.Pos()), contractKept, needed))
		}
	}
	protected := textsOf(asked)
	for _, key := range safetyKeys {
		if !protected[key] {
			problems = append(problems, fmt.Sprintf("%s: %s leaves out %s: a theme could change the row that says how freely Zest may act", at(asked.Pos()), safetyAsked, key))
		}
	}
	for _, name := range []string{contractRows, contractHide} {
		if mentions(functions[name], func(word string) bool { return slices.Contains(fixed, word) }) {
			problems = append(problems, fmt.Sprintf("%s: %s names a row of %s: a theme could hide or move what says how freely Zest may act", at(functions[name].Pos()), name, contractKept))
		}
	}
	return problems
}
