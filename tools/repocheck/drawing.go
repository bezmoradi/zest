package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	printsPrefix = "commit"
	printedField = "queue"
	startsWords  = "`%\"'(/"
)

var (
	drawnTypes      = []string{"span", "cell", "callMark", "messageMark", "patternRow"}
	drawnCalls      = []string{"Render", "commit", "drawn", "pattern", "styledRun"}
	drawnThrough    = []string{"th", "theme", "lipgloss"}
	contractDrawing = []string{"display.go", "exceptions.go", "part-answer.go", "part-items.go", "part-line.go", "part-list.go", "part-message.go", "part-pattern.go", "part-prompt.go", "part-record.go", "part-report.go", "part-result.go", "part-step.go", "part-work.go", "row-under.go", "theme.go"}
	takesWords      = []string{"commitBlocks", "commitCall", "commitCommand", "commitDenied", "commitDone", "commitError", "commitExactCall", "commitInfo", "commitList", "commitNote", "commitNotice", "commitOutcome", "commitOutput", "commitOwnOutput", "commitPrompt", "commitPromptNote", "commitRefused", "commitReport", "commitTip", "commitWarning"}
	signName        = regexp.MustCompile(`^glyph[A-Z]`)
)

var directDrawing = []string{
	"ask-kinds.go",
	"at.go",
	"attach.go",
	"builder-mode.go",
	"connect.go",
	"detail.go",
	"export.go",
	"extensions.go",
	"format.go",
	"hooks.go",
	"input.go",
	"markdown-code.go",
	"markdown-inline.go",
	"mcp.go",
	"model-list.go",
	"model.go",
	"modes.go",
	"notify.go",
	"other-server.go",
	"own-command.go",
	"panel.go",
	"part-code.go",
	"part-field.go",
	"part-server.go",
	"part-title.go",
	"prompt-text.go",
	"prompts.go",
	"provider-key.go",
	"question.go",
	"read.go",
	"review.go",
	"rules.go",
	"saved-prompts.go",
	"saves.go",
	"sessions.go",
	"settings-list.go",
	"settings-lists.go",
	"settings-values.go",
	"settings.go",
	"sign-in.go",
	"slash.go",
	"spacing.go",
	"suggest.go",
	"undo.go",
	"update.go",
	"verbosity.go",
	"view.go",
	"welcome.go",
}

func doorsOf(files map[string]*ast.File) []string {
	doors := slices.Clone(drawnCalls)
	for _, name := range contractDrawing {
		if files[name] == nil {
			continue
		}
		for _, defined := range definedNames(files[name]) {
			if strings.HasPrefix(defined, printsPrefix) && !slices.Contains(takesWords, defined) {
				doors = append(doors, defined)
			}
		}
	}
	return doors
}

func drawsDirectly(file *ast.File, read adapterTypes, doors []string) token.Pos {
	at := token.NoPos
	words, given := map[ast.Node]bool{}, givenIn(file, read)
	ast.Inspect(file, func(n ast.Node) bool {
		found := false
		switch n := n.(type) {
		case *ast.CompositeLit:
			kind := n.Type
			for {
				list, ok := kind.(*ast.ArrayType)
				if !ok {
					break
				}
				kind = list.Elt
			}
			name, ok := kind.(*ast.Ident)
			found = ok && slices.Contains(drawnTypes, name.Name) && !words[n]
		case *ast.CallExpr:
			found = slices.Contains(doors, calledName(n))
			if slices.Contains(takesWords, calledName(n)) {
				for _, arg := range n.Args {
					words[arg] = true
					found = found || !given.startsAsWords(arg)
				}
			}
		case *ast.Ident:
			found = slices.Contains(drawnThrough, n.Name) || signName.MatchString(n.Name)
		case *ast.AssignStmt:
			for _, to := range n.Lhs {
				field, ok := to.(*ast.SelectorExpr)
				found = found || ok && field.Sel.Name == printedField && read.isOf(read.info.Types[field.X].Type, "model")
			}
		}
		if found && at == token.NoPos {
			at = n.Pos()
		}
		return at == token.NoPos
	})
	return at
}

type givenTexts struct {
	read   adapterTypes
	values map[types.Object][]ast.Expr
}

func givenIn(file *ast.File, read adapterTypes) givenTexts {
	given := givenTexts{read, map[types.Object][]ast.Expr{}}
	keep := func(name ast.Expr, value ast.Expr) {
		if name, ok := name.(*ast.Ident); ok {
			if object := cmp.Or(read.info.Defs[name], read.info.Uses[name]); object != nil {
				given.values[object] = append(given.values[object], value)
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch set := n.(type) {
		case *ast.AssignStmt:
			if len(set.Lhs) == len(set.Rhs) && (set.Tok == token.DEFINE || set.Tok == token.ASSIGN) {
				for i, name := range set.Lhs {
					keep(name, set.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if len(set.Names) == len(set.Values) {
				for i, name := range set.Names {
					keep(name, set.Values[i])
				}
			}
		}
		return true
	})
	return given
}

func (g givenTexts) startsAsWords(text ast.Expr) bool {
	if value := g.read.info.Types[text].Value; value != nil {
		if value.Kind() != constant.String || constant.StringVal(value) == "" {
			return true
		}
		first, _ := utf8.DecodeRuneInString(constant.StringVal(value))
		return unicode.In(first, unicode.L, unicode.N) || strings.ContainsRune(startsWords, first)
	}
	switch text := text.(type) {
	case *ast.ParenExpr:
		return g.startsAsWords(text.X)
	case *ast.BinaryExpr:
		return g.startsAsWords(text.X)
	case *ast.CompositeLit:
		return len(text.Elts) == 0 || g.startsAsWords(text.Elts[0])
	case *ast.KeyValueExpr:
		return g.startsAsWords(text.Value)
	case *ast.CallExpr:
		return calledName(text) != "Sprintf" || g.startsAsWords(text.Args[0])
	case *ast.Ident:
		object := g.read.info.Uses[text]
		values := g.values[object]
		delete(g.values, object)
		return !slices.ContainsFunc(values, func(value ast.Expr) bool { return !g.startsAsWords(value) })
	}
	return true
}

func besideTheContract(direct map[string]string) []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(direct)) {
		listed := slices.Contains(directDrawing, name)
		switch draws := direct[name] != ""; {
		case slices.Contains(contractDrawing, name):
		case draws && !listed:
			problems = append(problems, fmt.Sprintf("%s draws its own texts (a style, a sign, an indent, a message that takes more than words, or one of %s): draw it through the contract in %s", direct[name], strings.Join(slices.Concat(drawnTypes, drawnCalls), ", "), contractPackage))
		case listed && !draws:
			problems = append(problems, fmt.Sprintf("tools/repocheck/drawing.go: %s/%s draws nothing of its own any more: take it off directDrawing", screensPackage, name))
		}
	}
	for _, name := range slices.Concat(directDrawing, contractDrawing) {
		if _, there := direct[name]; !there {
			problems = append(problems, fmt.Sprintf("tools/repocheck/drawing.go: %s/%s isn't there any more: take it off the list", screensPackage, name))
		}
	}
	return problems
}
