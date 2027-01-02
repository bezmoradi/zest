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
	screenDomain     = "internal/core/screen/domain"
	settingsVariable = "settingsTable"
	settingsDocs     = "docs/reference/commands.md"
	settingsHeader   = "| Heading | Setting | Key |"
	configPackage    = "configs"
	keysPackage      = "internal/core/permission/domain"
	configLists      = "listKinds"
	configLimits     = "limitSetting"
	listInTable      = "TelemetryHeadersKey"
	oneModelsKeys    = "provider.*.models."
	anyText          = "*"
)

type codedSetting struct {
	key  string
	name string
	row  string
}

func checkSettings(root string) ([]string, error) {
	settings, err := codedSettings(root)
	if err != nil {
		return nil, err
	}
	documented, err := documentedSettings(filepath.Join(root, filepath.FromSlash(settingsDocs)))
	if err != nil {
		return nil, err
	}
	configured, lists, err := configKeys(root)
	if err != nil {
		return nil, err
	}
	var problems, keys, coded []string
	for _, setting := range settings {
		keys, coded = append(keys, setting.key), append(coded, setting.row)
	}
	for _, key := range configured {
		if !slices.Contains(keys, key) && !strings.HasPrefix(key, oneModelsKeys) {
			problems = append(problems, fmt.Sprintf("%s: %s has no row for %s, which the config file takes, so /settings would fail to open", settingsPackage, settingsVariable, key))
		}
	}
	for _, key := range keys {
		if !slices.Contains(configured, key) && !slices.Contains(lists, key) {
			problems = append(problems, fmt.Sprintf("%s: %s has a row for %s, which isn't a setting or a list of the config file", settingsPackage, settingsVariable, key))
		}
	}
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

func parsePackage(dir string) ([]*ast.File, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	files := make([]*ast.File, 0, len(paths))
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, nil
}

func eachNamedValue(files []*ast.File, visit func(name string, value ast.Expr)) {
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				for i, value := range n.Values {
					visit(n.Names[i].Name, value)
				}
			case *ast.AssignStmt:
				if name, ok := n.Lhs[0].(*ast.Ident); ok && len(n.Lhs) == 1 {
					visit(name.Name, n.Rhs[0])
				}
			}
			return true
		})
	}
}

func namedTexts(files []*ast.File) map[string]string {
	texts := map[string]string{}
	eachNamedValue(files, func(name string, value ast.Expr) {
		if text := writtenText(value, texts); !strings.HasPrefix(text, anyText) {
			texts[name] = text
		}
	})
	return texts
}

func writtenText(e ast.Expr, texts map[string]string) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		if text, ok := literalText(e); ok {
			return text
		}
	case *ast.Ident:
		if text, ok := texts[e.Name]; ok {
			return text
		}
	case *ast.SelectorExpr:
		return writtenText(e.Sel, texts)
	case *ast.BinaryExpr:
		return writtenText(e.X, texts) + writtenText(e.Y, texts)
	}
	return anyText
}

func configKeys(root string) (keys, lists []string, err error) {
	files, err := parsePackage(filepath.Join(root, configPackage))
	if err != nil {
		return nil, nil, err
	}
	imported, err := parsePackage(filepath.Join(root, filepath.FromSlash(keysPackage)))
	if err != nil {
		return nil, nil, err
	}
	texts := namedTexts(slices.Concat(imported, files))
	eachNamedValue(files, func(name string, value ast.Expr) {
		if literal, ok := value.(*ast.CompositeLit); ok && name == configLists {
			for _, e := range literal.Elts {
				if pair, ok := e.(*ast.KeyValueExpr); ok {
					lists = append(lists, writtenText(pair.Key, texts))
				}
			}
		}
	})
	if len(lists) == 0 {
		return nil, nil, fmt.Errorf("%s declares no %s", configPackage, configLists)
	}
	lists = slices.DeleteFunc(lists, func(key string) bool { return key == texts[listInTable] })
	add := func(e ast.Expr) {
		key := writtenText(e, texts)
		inList := slices.ContainsFunc(lists, func(list string) bool { return key == list || strings.HasPrefix(key, list+".") })
		if !inList && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				return n.Name.Name != configLimits
			case *ast.CallExpr:
				if called, ok := n.Fun.(*ast.Ident); ok && called.Name == configLimits {
					add(n.Args[0])
				}
			case *ast.KeyValueExpr:
				if field, ok := n.Key.(*ast.Ident); ok && field.Name == "Key" {
					add(n.Value)
				}
			}
			return true
		})
	}
	if len(keys) == 0 {
		return nil, nil, fmt.Errorf("%s names no setting's key", configPackage)
	}
	for _, key := range slices.Concat(lists, keys) {
		if strings.HasPrefix(key, anyText) {
			return nil, nil, fmt.Errorf("%s has a setting whose key can't be read from the code; write it as text or a constant", configPackage)
		}
	}
	return keys, lists, nil
}

func codedSettings(root string) ([]codedSetting, error) {
	files, err := parsePackage(filepath.Join(root, filepath.FromSlash(settingsPackage)))
	if err != nil {
		return nil, err
	}
	core, err := parsePackage(filepath.Join(root, filepath.FromSlash(screenDomain)))
	if err != nil {
		return nil, err
	}
	texts := namedTexts(slices.Concat(core, files))
	var table *ast.CompositeLit
	eachNamedValue(files, func(name string, value ast.Expr) {
		if literal, ok := value.(*ast.CompositeLit); ok && name == settingsVariable {
			table = literal
		}
	})
	if table == nil {
		return nil, fmt.Errorf("%s declares no %s", settingsPackage, settingsVariable)
	}
	settings := make([]codedSetting, 0, len(table.Elts))
	for _, element := range table.Elts {
		setting, err := settingRow(element, texts)
		if err != nil {
			return nil, err
		}
		settings = append(settings, setting)
	}
	return settings, nil
}

func settingRow(element ast.Expr, texts map[string]string) (codedSetting, error) {
	literal, ok := element.(*ast.CompositeLit)
	if !ok {
		return codedSetting{}, fmt.Errorf("an entry of %s isn't written as {key: …}", settingsVariable)
	}
	fields := map[string]string{}
	for _, e := range literal.Elts {
		pair, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return codedSetting{}, fmt.Errorf("an entry of %s doesn't name its fields", settingsVariable)
		}
		field, ok := pair.Key.(*ast.Ident)
		if !ok {
			return codedSetting{}, fmt.Errorf("an entry of %s doesn't name its fields", settingsVariable)
		}
		if text := writtenText(pair.Value, texts); text != anyText {
			fields[field.Name] = text
		}
	}
	for _, field := range []string{"key", "heading", "name"} {
		if fields[field] == "" {
			return codedSetting{}, fmt.Errorf("an entry of %s has no %s that can be read: %v", settingsVariable, field, fields)
		}
	}
	shown := strings.Replace(fields["key"], "provider.*.", "provider.<name>.", 1)
	return codedSetting{key: fields["key"], name: fields["name"], row: fmt.Sprintf("| %s | %s | `%s` |", fields["heading"], fields["name"], shown)}, nil
}

func literalText(e ast.Expr) (string, bool) {
	literal, ok := e.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(literal.Value)
	return text, err == nil
}
