package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	exceptionsFile = "exceptions.go"
	standInsFile   = "symbols.go"
	markType       = "Mark"
	markText       = "Text"
	markStandIn    = "ASCII"

	ownMarksFunction = "OwnMarks"
	ownStandIn       = "StandIn"
	ownBefore        = "Before"
)

var (
	ownSymbols = map[string]string{"theme.go": "✓•─", "view.go": "•"}
)

func takesNothing(files map[string]*ast.File, at func(token.Pos) string) ([]string, error) {
	for _, file := range files {
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok || function.Recv != nil || function.Name.Name != patternFunction {
				continue
			}
			if function.Type.Params.NumFields() > 0 {
				return []string{fmt.Sprintf("%s: %s takes nothing: a pattern never holds or sees the words it stands around", at(function.Pos()), patternFunction)}, nil
			}
			return nil, nil
		}
	}
	return nil, fmt.Errorf("%s has no function %s, which gives the patterns", itemsPackage, patternFunction)
}

type conversationMark struct {
	symbol  string
	standIn string
	pos     token.Pos
}

func marksOf(files map[string]*ast.File) []conversationMark {
	var marks []conversationMark
	for _, name := range inOrder(files) {
		ast.Inspect(files[name], func(n ast.Node) bool {
			literal, ok := n.(*ast.CompositeLit)
			if !ok || !isMarks(literal.Type) {
				return true
			}
			for _, element := range literal.Elts {
				mark, ok := element.(*ast.CompositeLit)
				if !ok {
					continue
				}
				fields, _ := fieldsOf(mark)
				marks = append(marks, conversationMark{fields[markText], fields[markStandIn], mark.Pos()})
			}
			return false
		})
	}
	return marks
}

type ownMark struct {
	symbol  string
	standIn string
	shared  bool
}

func ownMarksOf(contract map[string]*ast.File) []ownMark {
	var own []ownMark
	for _, file := range contract {
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok || function.Name.Name != ownMarksFunction {
				continue
			}
			if list := listGiven(function); list != nil {
				for _, element := range list.Elts {
					if mark, ok := element.(*ast.CompositeLit); ok {
						fields, given := fieldsOf(mark)
						own = append(own, ownMark{fields[markText], fields[ownStandIn], given[ownBefore]})
					}
				}
			}
		}
	}
	return own
}

func fieldsOf(literal *ast.CompositeLit) (texts map[string]string, given map[string]bool) {
	texts, given = map[string]string{}, map[string]bool{}
	for _, field := range literal.Elts {
		if pair, ok := field.(*ast.KeyValueExpr); ok {
			if key, ok := pair.Key.(*ast.Ident); ok {
				texts[key.Name], _ = literalText(pair.Value)
				given[key.Name] = true
			}
		}
	}
	return texts, given
}

func signsOf(file *ast.File) map[string]token.Pos {
	signs := map[string]token.Pos{}
	ast.Inspect(file, func(n ast.Node) bool {
		given, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for _, value := range given.Values {
			text, ok := literalText(value)
			sign, size := utf8.DecodeRuneInString(text)
			if ok && text != "" && size == len(text) && sign != ' ' {
				signs[text] = value.Pos()
			}
		}
		return false
	})
	return signs
}

func keptApart(files, contract map[string]*ast.File, marks []conversationMark, at func(token.Pos) string) ([]string, error) {
	own := ownMarksOf(contract)
	if len(own) == 0 {
		return nil, fmt.Errorf("%s has no list %s, which says what no pattern may draw", contractPackage, ownMarksFunction)
	}
	signs := signsOf(files[exceptionsFile])
	for symbol, pos := range symbolsOf(files[exceptionsFile]) {
		signs[string(symbol)] = pos
	}
	isMark := func(symbol string) bool {
		return slices.ContainsFunc(marks, func(m conversationMark) bool { return m.symbol == symbol })
	}
	var problems []string
	for _, symbol := range slices.Sorted(maps.Keys(signs)) {
		if !slices.ContainsFunc(own, func(o ownMark) bool { return o.symbol == symbol }) {
			problems = append(problems, fmt.Sprintf("%s: %s is a mark that no pattern may draw: add it to %s in %s", at(signs[symbol]), symbol, ownMarksFunction, contractPackage))
		}
	}
	standIns := standInsOf(files[standInsFile])
	for _, mark := range own {
		_, drawn := signs[mark.symbol]
		switch {
		case !mark.shared && !drawn:
			problems = append(problems, fmt.Sprintf("%s: %s holds %s, which %s doesn't draw any more", contractPackage, ownMarksFunction, mark.symbol, exceptionsFile))
		case mark.shared && !isMark(mark.symbol):
			problems = append(problems, fmt.Sprintf("%s: %s lets a pattern draw %s, which isn't a mark of the conversation any more", contractPackage, ownMarksFunction, mark.symbol))
		}
		text := standIns[mark.symbol]
		sign, _ := utf8.DecodeRuneInString(text)
		if text != "" && unicode.In(sign, unicode.P, unicode.S) && !slices.ContainsFunc(own, func(o ownMark) bool { return o.standIn == text }) {
			problems = append(problems, fmt.Sprintf("%s: %s stands in for %s, which only Zest itself may draw: add it to %s", contractPackage, text, mark.symbol, ownMarksFunction))
		}
	}
	for _, mark := range marks {
		if slices.ContainsFunc(own, func(o ownMark) bool {
			return !o.shared && (o.symbol == mark.symbol || o.standIn != "" && o.standIn == mark.standIn)
		}) {
			problems = append(problems, fmt.Sprintf("%s: the mark %s, or its stand-in, is one that only Zest itself may draw (%s)", at(mark.pos), mark.symbol, ownMarksFunction))
		}
		if text, both := standIns[mark.symbol]; both && text != mark.standIn {
			problems = append(problems, fmt.Sprintf("%s: the mark %s has the stand-in %q, and %s puts %q for the same symbol in a text", at(mark.pos), mark.symbol, mark.standIn, standInsFile, text))
		}
	}
	return problems, nil
}

func isMarks(kind ast.Expr) bool {
	list, ok := kind.(*ast.ArrayType)
	if !ok {
		return false
	}
	of, ok := list.Elt.(*ast.SelectorExpr)
	return ok && of.Sel.Name == markType
}

func besideThePatterns(files map[string]*ast.File, marks []conversationMark, at func(token.Pos) string) ([]string, error) {
	if len(marks) == 0 {
		return nil, fmt.Errorf("%s lists no mark", itemsPackage)
	}
	if files[exceptionsFile] == nil {
		return nil, fmt.Errorf("%s has no %s, the list of what no pattern may draw", screensPackage, exceptionsFile)
	}
	exceptions := symbolsOf(files[exceptionsFile])
	isMark := func(symbol rune) bool {
		return slices.ContainsFunc(marks, func(m conversationMark) bool { return m.symbol == string(symbol) })
	}
	var problems []string
	for _, name := range inOrder(files) {
		symbols := symbolsOf(files[name])
		for _, symbol := range ownSymbols[name] {
			if _, written := symbols[symbol]; !written || !isMark(symbol) {
				problems = append(problems, fmt.Sprintf("tools/repocheck/patterns.go: %s/%s doesn't need its exception for %c any more", screensPackage, name, symbol))
			}
		}
		if name != exceptionsFile && name != standInsFile {
			for symbol, pos := range symbols {
				_, own := exceptions[symbol]
				switch {
				case strings.ContainsRune(ownSymbols[name], symbol):
				case own:
					problems = append(problems, fmt.Sprintf("%s: %c is one of the marks that only Zest itself may draw: use its name from %s", at(pos), symbol, exceptionsFile))
				case isMark(symbol):
					problems = append(problems, fmt.Sprintf("%s: %c is a mark of the conversation: only a pattern in %s may draw it", at(pos), symbol, itemsPackage))
				}
			}
		}
	}
	return problems, nil
}
