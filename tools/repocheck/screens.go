package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	screensPackage  = "internal/adapters/frontends/tui"
	partPrefix      = "part-"
	standInsName    = "plainSymbols"
	oneCellSymbols  = "↬↳⊞▸►⚑✎✓✗❖␣⇥"
	widthProbe      = "§"
	firstWideLetter = '\u3000'
)

type sharedPart struct {
	what   string
	names  []string
	calls  []string
	texts  []string
	keys   []string
	alsoIn []string
}

var sharedParts = []sharedPart{
	{
		what:   "a line with texts on it belongs to part-line.go: draw lineTexts",
		names:  []string{"ruleChar", "lineEnds"},
		texts:  []string{"─"},
		alsoIn: []string{"symbols.go"},
	},
	{
		what:  "a row, its arrow or its columns belong to part-list.go: give a screen.Record to a list or a report",
		names: []string{"glyphSelected", "glyphRunning", "rowLead", "belowRow", "columnGap", "newTable", "newRowList"},
		texts: []string{"▸"},
	},
	{
		what:   "a message's mark and color belong to the patterns, or to exceptions.go: give cells to commitDone, commitInfo, commitWarning, commitError, commitOutcome or commitCall",
		names:  []string{"glyphDone", "glyphError", "glyphNotice", "glyphResult"},
		texts:  []string{"✓", "✗", "↳"},
		alsoIn: []string{"prompts.go"},
	},
	{
		what:   "moving in a list or a long text belongs to part-move.go: call moved, stepped or scrolled",
		keys:   []string{"up", "down", "pgup", "pgdown"},
		alsoIn: []string{"extensions.go", "keys.go", "prompt-text.go"},
	},
	{
		what:   "a title and what stands beside it belong to part-title.go: call titleLines, or noteLines for a line under it",
		names:  []string{"strong"},
		alsoIn: []string{"prompt-text.go", "prompts.go"},
	},
	{
		what:   "the wording of key hints belongs to part-keys.go: join its constants with separator",
		texts:  []string{"↑↓", "Up/Down", "Esc to ", "Enter to "},
		alsoIn: []string{"aside.go", "prompts.go"},
	},
	{
		what:   "turning a pressed key into its letter belongs to part-keys.go: call strokeOf, so that both cases and Caps Lock work",
		calls:  []string{"Keystroke"},
		alsoIn: []string{"shortcut.go"},
	},
	{
		what:   "a text field, its › and its cursor belong to part-field.go: call lineField.line or filterTitle",
		names:  []string{"accentRegular", "glyphUser"},
		texts:  []string{"›"},
		alsoIn: []string{"input.go", "model.go", "sign-in.go", "suggest.go", "symbols.go", "view.go"},
	},
	{
		what:  "narrowing the choices of a list to what was typed belongs to part-filter.go: call filterOf and narrow",
		names: []string{"matching"},
	},
	{
		what:  "a command in a sentence belongs to part-code.go: put it in backticks and call prose",
		names: []string{"typedCommand"},
	},
	{
		what:   "cleaning a text from outside belongs to part-code.go: call sanitize, reveal, revealLine or errorText, which keep its backticks",
		calls:  []string{"Sanitize", "Reveal", "RevealLine"},
		alsoIn: []string{"export.go"},
	},
	{
		what:  "the steps of adding or testing a server belong to part-server.go: call newServerForm or newModelTest",
		names: []string{"serverFields", "serverModel", "serverRefused", "serverSize"},
	},
	{
		what:  "a time belongs to part-time.go: call timeShown",
		names: []string{"clockShown"},
		texts: []string{"15:04", "UTC"},
	},
}

var drawsCommands = []string{"cell", "commitDone", "commitError", "commitFailure", "commitInfo", "commitNote", "commitOutcome", "commitRefused", "commitWarning", "prose", "problemRows", "warningLines", "noteLines"}

var cleansOutsideText = []string{"sanitize", "holding", "errorText"}

func checkScreens(root string) ([]string, error) {
	folder := filepath.Join(root, filepath.FromSlash(screensPackage))
	paths, err := filepath.Glob(filepath.Join(folder, "*.go"))
	if err != nil {
		return nil, err
	}
	set := token.NewFileSet()
	var problems, defined, seen []string
	needed := map[string]bool{}
	drawn, files := map[rune]string{}, map[string]*ast.File{}
	covered := []rune(widthProbe + oneCellSymbols)
	for _, path := range paths {
		name := filepath.Base(path)
		seen = append(seen, name)
		file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		defined = append(defined, definedNames(file)...)
		for symbol := range standInsOf(file) {
			covered = append(covered, []rune(symbol)...)
		}
		for symbol, pos := range symbolsOf(file) {
			drawn[symbol] = fmt.Sprintf("%s/%s:%d", screensPackage, name, set.Position(pos).Line)
		}
		files[name] = file
		if strings.HasPrefix(name, partPrefix) || name == "theme.go" || name == exceptionsFile {
			continue
		}
		for _, pos := range bareErrors(file) {
			problems = append(problems, fmt.Sprintf("%s/%s:%d: an error's text can hold others' words: draw it with errorText, or a command in it looks like Zest's own", screensPackage, name, set.Position(pos).Line))
		}
		for _, part := range sharedParts {
			uses := usesOf(file, part)
			if slices.Contains(part.alsoIn, name) {
				needed[part.what+name] = len(uses) > 0
				continue
			}
			for _, use := range uses {
				at := set.Position(use.pos)
				problems = append(problems, fmt.Sprintf("%s/%s:%d: %s: %s", screensPackage, name, at.Line, use.text, part.what))
			}
		}
	}
	for _, part := range sharedParts {
		for _, name := range part.names {
			if !slices.Contains(defined, name) {
				problems = append(problems, fmt.Sprintf("tools/repocheck/screens.go: no file of %s defines %s any more", screensPackage, name))
			}
		}
		for _, name := range part.alsoIn {
			if !needed[part.what+name] {
				problems = append(problems, fmt.Sprintf("tools/repocheck/screens.go: %s/%s doesn't need its exception any more: %s", screensPackage, name, part.what))
			}
		}
	}
	items, err := parsedFiles(token.NewFileSet(), root, itemsPackage)
	if err != nil {
		return nil, err
	}
	for _, mark := range marksOf(items) {
		if mark.standIn != "" {
			covered = append(covered, []rune(mark.symbol)...)
		}
	}
	for _, name := range inOrder(items) {
		for symbol := range symbolsOf(items[name]) {
			drawn[symbol] = itemsPackage + "/" + name
		}
	}
	read, err := typesOf(set, files)
	if err != nil {
		return nil, err
	}
	doors := doorsOf(files)
	direct := map[string]string{}
	for name, file := range files {
		if pos := drawsDirectly(file, read, doors); pos != token.NoPos {
			direct[name] = fmt.Sprintf("%s/%s:%d", screensPackage, name, set.Position(pos).Line)
		} else {
			direct[name] = ""
		}
	}
	if !slices.Contains(defined, localRecord) {
		problems = append(problems, fmt.Sprintf("tools/repocheck/records.go: no file of %s defines %s any more", screensPackage, localRecord))
	}
	makers := recordMakers(files)
	for _, name := range inOrder(files) {
		if !slices.Contains(contractDrawing, name) {
			problems = append(problems, signsInRecords(files[name], read, makers, func(pos token.Pos) string {
				return fmt.Sprintf("%s/%s:%d", screensPackage, name, set.Position(pos).Line)
			})...)
		}
	}
	problems = append(problems, besideTheContract(direct)...)
	for _, symbol := range slices.Sorted(maps.Keys(drawn)) {
		if !slices.Contains(covered, symbol) {
			problems = append(problems, fmt.Sprintf("%s: %c has no stand-in for terminals that draw it two cells wide: add one to %s in symbols.go, or, when Unicode doesn't list its width as ambiguous, add it to oneCellSymbols in tools/repocheck/screens.go", drawn[symbol], symbol, standInsName))
		}
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("no file was checked")
	}
	fmt.Fprintf(os.Stderr, "repocheck screens: %d file(s) checked, %d still draw without the contract\n", len(seen)+len(items), len(directDrawing))
	return problems, nil
}

type partUse struct {
	pos  token.Pos
	text string
}

func usesOf(file *ast.File, part sharedPart) []partUse {
	var uses []partUse
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if slices.Contains(part.names, n.Name) || slices.Contains(part.calls, n.Name) {
				uses = append(uses, partUse{n.Pos(), n.Name})
			}
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(n.Value)
			if err != nil {
				return true
			}
			if slices.Contains(part.keys, text) || slices.ContainsFunc(part.texts, func(t string) bool { return strings.Contains(text, t) }) {
				uses = append(uses, partUse{n.Pos(), n.Value})
			}
		}
		return true
	})
	return uses
}

func bareErrors(file *ast.File) []token.Pos {
	var bare []token.Pos
	inDrawing := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if slices.Contains(cleansOutsideText, calledName(n)) {
				return false
			}
			if len(n.Args) == 0 && calledName(n) == "Error" {
				bare = append(bare, n.Pos())
			}
		case *ast.FuncLit:
			return false
		}
		return true
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if slices.Contains(drawsCommands, calledName(n)) {
				for _, arg := range n.Args {
					ast.Inspect(arg, inDrawing)
				}
				return false
			}
		case *ast.CompositeLit:
			if name, ok := n.Type.(*ast.Ident); ok && slices.Contains(drawsCommands, name.Name) {
				for _, element := range n.Elts {
					ast.Inspect(element, inDrawing)
				}
				return false
			}
		}
		return true
	})
	return bare
}

func calledName(call *ast.CallExpr) string {
	switch called := call.Fun.(type) {
	case *ast.Ident:
		return called.Name
	case *ast.SelectorExpr:
		return called.Sel.Name
	}
	return ""
}

func symbolsOf(file *ast.File) map[rune]token.Pos {
	symbols := map[rune]token.Pos{}
	ast.Inspect(file, func(n ast.Node) bool {
		literal, ok := n.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING && literal.Kind != token.CHAR {
			return true
		}
		text, err := strconv.Unquote(literal.Value)
		if err != nil {
			return true
		}
		for _, r := range text {
			if r > unicode.MaxASCII && r < firstWideLetter && unicode.IsPrint(r) {
				symbols[r] = n.Pos()
			}
		}
		return true
	})
	return symbols
}

func standInsOf(file *ast.File) map[string]string {
	standIns := map[string]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || spec.Names[0].Name != standInsName {
			return true
		}
		if pairs, ok := spec.Values[0].(*ast.CompositeLit); ok {
			for i := 0; i+1 < len(pairs.Elts); i += 2 {
				if symbol, ok := literalText(pairs.Elts[i]); ok {
					standIns[symbol], _ = literalText(pairs.Elts[i+1])
				}
			}
		}
		return false
	})
	return standIns
}

func definedNames(file *ast.File) []string {
	var names []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			names = append(names, n.Name.Name)
		case *ast.ValueSpec:
			for _, name := range n.Names {
				names = append(names, name.Name)
			}
		case *ast.TypeSpec:
			names = append(names, n.Name.Name)
		case *ast.Field:
			for _, name := range n.Names {
				names = append(names, name.Name)
			}
		}
		return true
	})
	return names
}
