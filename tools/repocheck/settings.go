package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	settingsPackage  = "internal/adapters/frontends/tui"
	settingsVariable = "settingsTable"
	settingsDocs     = "docs/reference/commands.md"
	settingsHeader   = "| Heading | Setting | Key |"
)

func checkSettings(root string) ([]string, error) {
	coded, err := codedSettings(filepath.Join(root, filepath.FromSlash(settingsPackage)))
	if err != nil {
		return nil, err
	}
	documented, err := documentedSettings(filepath.Join(root, filepath.FromSlash(settingsDocs)))
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, row := range coded {
		if !slices.Contains(documented, row) {
			problems = append(problems, fmt.Sprintf("%s: the table of settings lacks this row of %s: %s", settingsDocs, settingsVariable, row))
		}
	}
	for _, row := range documented {
		if !slices.Contains(coded, row) {
			problems = append(problems, fmt.Sprintf("%s: %s has no such row: %s", settingsDocs, settingsVariable, row))
		}
	}
	if len(problems) == 0 && !slices.Equal(coded, documented) {
		problems = append(problems, fmt.Sprintf("%s: the table of settings has the rows of %s in another order", settingsDocs, settingsVariable))
	}
	return problems, nil
}

func documentedSettings(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	_, table, found := strings.Cut(string(data), settingsHeader+"\n|---|---|---|\n")
	if !found {
		return nil, fmt.Errorf("%s has no table that starts with %s", settingsDocs, settingsHeader)
	}
	var rows []string
	for line := range strings.Lines(table) {
		if !strings.HasPrefix(line, "|") {
			break
		}
		rows = append(rows, strings.TrimSpace(line))
	}
	return rows, nil
}

func codedSettings(dir string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	texts := map[string]string{}
	var table *ast.CompositeLit
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return nil, err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range spec.Names {
				if i >= len(spec.Values) {
					break
				}
				if text, ok := literalText(spec.Values[i]); ok {
					texts[name.Name] = text
				}
				if literal, ok := spec.Values[i].(*ast.CompositeLit); ok && name.Name == settingsVariable {
					table = literal
				}
			}
			return true
		})
	}
	if table == nil {
		return nil, fmt.Errorf("%s declares no %s", settingsPackage, settingsVariable)
	}
	rows := make([]string, 0, len(table.Elts))
	for _, element := range table.Elts {
		row, err := settingRow(element, texts)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func settingRow(element ast.Expr, texts map[string]string) (string, error) {
	literal, ok := element.(*ast.CompositeLit)
	if !ok {
		return "", fmt.Errorf("an entry of %s isn't written as {key: …}", settingsVariable)
	}
	fields := map[string]string{}
	for _, e := range literal.Elts {
		pair, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return "", fmt.Errorf("an entry of %s doesn't name its fields", settingsVariable)
		}
		field, ok := pair.Key.(*ast.Ident)
		if !ok {
			return "", fmt.Errorf("an entry of %s doesn't name its fields", settingsVariable)
		}
		if text, ok := literalText(pair.Value); ok {
			fields[field.Name] = text
		} else if constant, ok := pair.Value.(*ast.Ident); ok {
			fields[field.Name] = texts[constant.Name]
		}
	}
	for _, field := range []string{"key", "heading", "name"} {
		if fields[field] == "" {
			return "", fmt.Errorf("an entry of %s has no %s that can be read: %v", settingsVariable, field, fields)
		}
	}
	key := strings.Replace(fields["key"], "provider.*.", "provider.<name>.", 1)
	return fmt.Sprintf("| %s | %s | `%s` |", fields["heading"], fields["name"], key), nil
}

func literalText(e ast.Expr) (string, bool) {
	literal, ok := e.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(literal.Value)
	return text, err == nil
}
