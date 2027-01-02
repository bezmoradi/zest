package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	shellCommand = "zest"
	problemField = "Problem"
	commandAlone = `^(?:zest(?: [a-z*%-]+){0,2}|/[a-z][a-z-]*(?: \*)*|(?:--[a-z][a-z-]*(?:=\S*)?\s*)+)$`
	textStart    = `(?:^|[\s("'])`
	textEnd      = `(?:[\s.,;:)"'?*=]|$)`
)

var (
	shellUse      = regexp.MustCompile(`^[a-z]+`)
	aloneInText   = regexp.MustCompile(commandAlone)
	typedFolders  = []string{"cmd/zest", "configs", "internal/adapters", "internal/core/agent/services", "internal/core/permission", "internal/core/session"}
	sourceFolders = []string{"cmd", "configs", "internal"}
	plainErrors   = []string{"fmt.Errorf", "errors.New"}
	listedFields  = []string{"Use", "key", "fill"}
	exampleLine   = regexp.MustCompile(`(?m)^  zest .*$`)
	ownCommand    = regexp.MustCompile("`(?:(?:zest|/(?:%s|[a-z-]+))(?: [^`]*)?|--[a-z%][^`]*)`")
	flagMethods   = regexp.MustCompile(`^(?:Bool|Int|String|StringSlice|StringArray|Duration)VarP?$`)
)

type typedCommands struct {
	bare      *regexp.Regexp
	positions *token.FileSet
	root      string
	problems  []string
	read      int
}

func checkTyped(root string) ([]string, error) {
	slash, err := codedCommands(root)
	if err != nil {
		return nil, err
	}
	words, options, err := shellWords(root)
	if err != nil {
		return nil, err
	}
	c := typedCommands{
		bare:      regexp.MustCompile(textStart + `(` + strings.Join(slash, "|") + `|/%s|--(?:%s|` + strings.Join(options, "|") + `)|` + shellCommand + ` (?:--[a-z]+|` + strings.Join(words, "|") + `))` + textEnd),
		positions: token.NewFileSet(),
		root:      root,
	}
	for _, folder := range typedFolders {
		if err := c.walk(folder, c.checkFile); err != nil {
			return nil, err
		}
	}
	for _, folder := range sourceFolders {
		if err := c.walk(folder, c.checkErrors); err != nil {
			return nil, err
		}
	}
	if c.read == 0 {
		return nil, errors.New("typed: no text was found, so nothing was checked")
	}
	fmt.Fprintf(os.Stderr, "repocheck typed: %d text(s) checked for %d command(s) and option(s)\n", c.read, len(slash)+len(words)+len(options))
	return c.problems, nil
}

func (c *typedCommands) walk(folder string, check func(*ast.File)) error {
	return filepath.WalkDir(filepath.Join(c.root, filepath.FromSlash(folder)), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		file, err := parser.ParseFile(c.positions, path, nil, 0)
		if err != nil {
			return err
		}
		check(file)
		return nil
	})
}

func (c *typedCommands) checkFile(file *ast.File) {
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.KeyValueExpr:
			if name, ok := n.Key.(*ast.Ident); ok && slices.Contains(listedFields, name.Name) {
				return false
			}
		case *ast.CallExpr:
			if f, ok := n.Fun.(*ast.SelectorExpr); ok && flagMethods.MatchString(f.Sel.Name) {
				return false
			}
		case *ast.BinaryExpr, *ast.BasicLit:
			text := joinedText(n)
			if text == anyText {
				return true
			}
			c.checkText(n.Pos(), text)
			for _, value := range joinedValues(n) {
				ast.Inspect(value, visit)
			}
			return false
		}
		return true
	}
	ast.Inspect(file, visit)
}

func (c *typedCommands) checkErrors(file *ast.File) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if len(n.Args) > 0 && makesPlainError(n.Fun) {
				c.checkOwn(n.Args[0], "the error")
			}
		case *ast.KeyValueExpr:
			if name, ok := n.Key.(*ast.Ident); ok && name.Name == problemField {
				c.checkOwn(n.Value, "the problem")
			}
		}
		return true
	})
}

func makesPlainError(function ast.Expr) bool {
	f, ok := function.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	from, ok := f.X.(*ast.Ident)
	return ok && slices.Contains(plainErrors, from.Name+"."+f.Sel.Name)
}

func (c *typedCommands) checkOwn(value ast.Expr, what string) {
	ast.Inspect(value, func(n ast.Node) bool {
		text, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		command := ownCommand.FindString(joinedText(text))
		if command != "" {
			c.report(text.Pos(), fmt.Sprintf("%s names the command %s, which a screen shows as someone else's words; make it with conversation.OwnErrorf", what, command))
		}
		return command == ""
	})
}

func (c *typedCommands) checkText(at token.Pos, text string) {
	c.read++
	if aloneInText.MatchString(strings.TrimSpace(text)) {
		return
	}
	if m := c.bare.FindStringSubmatch(inlineCode.ReplaceAllString(exampleLine.ReplaceAllString(text, ""), "``")); m != nil {
		c.report(at, fmt.Sprintf("the command %s stands in a text without backticks; put them around it with its arguments", m[1]))
	}
}

func (c *typedCommands) report(at token.Pos, problem string) {
	where := c.positions.Position(at)
	shown, err := filepath.Rel(c.root, where.Filename)
	if err != nil {
		shown = where.Filename
	}
	c.problems = append(c.problems, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(shown), where.Line, problem))
}

func joinedText(e ast.Node) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		if text, ok := literalText(e); ok {
			return text
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return joinedText(e.X) + joinedText(e.Y)
		}
	case *ast.ParenExpr:
		return joinedText(e.X)
	}
	return anyText
}

func joinedValues(e ast.Node) []ast.Node {
	switch e := e.(type) {
	case *ast.BasicLit:
		return nil
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return append(joinedValues(e.X), joinedValues(e.Y)...)
		}
	case *ast.ParenExpr:
		return joinedValues(e.X)
	}
	return []ast.Node{e}
}

func shellWords(root string) (words, options []string, err error) {
	files, err := parsePackage(filepath.Join(root, filepath.FromSlash(guidePackage)))
	if err != nil {
		return nil, nil, err
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if name, ok := n.Key.(*ast.Ident); ok && name.Name == "Use" {
					if word := shellUse.FindString(writtenText(n.Value, nil)); word != "" && word != shellCommand && !slices.Contains(words, word) {
						words = append(words, word)
					}
				}
			case *ast.CallExpr:
				if f, ok := n.Fun.(*ast.SelectorExpr); ok && flagMethods.MatchString(f.Sel.Name) && len(n.Args) > 1 {
					if name := joinedText(n.Args[1]); name != anyText && !slices.Contains(options, name) {
						options = append(options, name)
					}
				}
			}
			return true
		})
	}
	if len(words) == 0 || len(options) == 0 {
		return nil, nil, fmt.Errorf("%s declares no command or no option", guidePackage)
	}
	return words, options, nil
}
