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
	commandsVariable = "slashCommands"
	guidePackage     = "cmd/zest"
	guideFile        = "guide.go"
	guideNameText    = "GuideName"
	documentsFolder  = "docs"
	readmeFile       = "README.md"
	skillsDocument   = "docs/reference/skills.md"
)

var pathsInDocuments = []string{"/dev", "/proc", "/responses", "/state", "/sys", "/tmp", "/v1"}

var (
	commandWord  = regexp.MustCompile(`^/[a-z][a-z0-9-]*`)
	namedCommand = regexp.MustCompile(`^(/[a-z][a-z0-9-]*)(?:\s|$)`)
	inlineCode   = regexp.MustCompile("`([^`]+)`")
	exampleSkill = regexp.MustCompile(`(?m)^---\nname: ([a-z][a-z0-9-]*)$`)
	fence        = regexp.MustCompile("^\\s*(?:```|~~~)")
)

type document struct {
	path  string
	text  string
	start int
}

func checkCommands(root string) ([]string, error) {
	commands, err := codedCommands(root)
	if err != nil {
		return nil, err
	}
	documents, err := userDocuments(root)
	if err != nil {
		return nil, err
	}
	guide, err := guideTexts(root)
	if err != nil {
		return nil, err
	}
	documents = append(documents, guide...)
	examples, err := exampleSkills(documents)
	if err != nil {
		return nil, err
	}
	var problems []string
	named := 0
	used := map[string]bool{}
	for _, d := range documents {
		d.eachNamedCommand(func(line int, name string) {
			named++
			switch {
			case slices.Contains(commands, name) || slices.Contains(examples, name):
			case slices.Contains(pathsInDocuments, name):
				used[name] = true
			default:
				problems = append(problems, fmt.Sprintf("%s:%d: Zest has no command %s; name one it has, or write a path or an example so that it doesn't read as a command", d.path, line, name))
			}
		})
	}
	if named == 0 {
		return nil, errors.New("commands: no document names a command, so nothing was checked")
	}
	for _, path := range pathsInDocuments {
		switch {
		case slices.Contains(commands, path):
			problems = append(problems, fmt.Sprintf("tools/repocheck: pathsInDocuments holds %s, which is a command", path))
		case !used[path]:
			problems = append(problems, fmt.Sprintf("tools/repocheck: pathsInDocuments holds %s, which no document names; remove it", path))
		}
	}
	fmt.Fprintf(os.Stderr, "repocheck commands: %d name(s) in the documents and the guide checked against %d command(s)\n", named, len(commands))
	return problems, nil
}

func codedCommands(root string) ([]string, error) {
	screens := filepath.Join(root, filepath.FromSlash(settingsPackage))
	files, err := parsePackage(screens)
	if err != nil {
		return nil, err
	}
	texts := namedTexts(files)
	var commands []string
	eachNamedValue(files, func(name string, value ast.Expr) {
		literal, ok := value.(*ast.CompositeLit)
		if !ok || name != commandsVariable {
			return
		}
		for _, row := range literal.Elts {
			commands = append(commands, commandWord.FindString(fieldText(row, "key", texts)))
		}
	})
	if len(commands) == 0 || slices.Contains(commands, "") {
		return nil, fmt.Errorf("%s: %s is missing, or has a command whose key can't be read from the code; write it as text or a constant", settingsPackage, commandsVariable)
	}
	settings, err := codedSettings(root)
	if err != nil {
		return nil, err
	}
	for _, s := range settings {
		commands = append(commands, "/"+strings.ToLower(strings.ReplaceAll(s.name, " ", "-")))
	}
	guide := texts[guideNameText]
	if guide == "" {
		return nil, fmt.Errorf("%s declares no %s", settingsPackage, guideNameText)
	}
	return append(commands, "/"+guide), nil
}

func fieldText(row ast.Expr, field string, texts map[string]string) string {
	literal, ok := row.(*ast.CompositeLit)
	if !ok {
		return ""
	}
	for _, e := range literal.Elts {
		if pair, ok := e.(*ast.KeyValueExpr); ok {
			if name, ok := pair.Key.(*ast.Ident); ok && name.Name == field {
				return writtenText(pair.Value, texts)
			}
		}
	}
	return ""
}

func userDocuments(root string) ([]document, error) {
	paths := []string{filepath.Join(root, readmeFile)}
	err := filepath.WalkDir(filepath.Join(root, documentsFolder), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && filepath.Ext(path) == ".md" {
			paths = append(paths, path)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(paths) == 1 {
		return nil, fmt.Errorf("%s holds no document", documentsFolder)
	}
	documents := make([]document, 0, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		shown, err := filepath.Rel(root, path)
		if err != nil {
			return nil, err
		}
		documents = append(documents, document{path: filepath.ToSlash(shown), text: string(data), start: 1})
	}
	return documents, nil
}

func guideTexts(root string) ([]document, error) {
	shown := guidePackage + "/" + guideFile
	files, err := parsePackage(filepath.Join(root, filepath.FromSlash(guidePackage)))
	if err != nil {
		return nil, err
	}
	texts := namedTexts(files)
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, filepath.Join(root, filepath.FromSlash(shown)), nil, 0)
	if err != nil {
		return nil, err
	}
	var found []document
	ast.Inspect(file, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if _, name := n.(*ast.Ident); !ok || name {
			return true
		}
		text := writtenText(e, texts)
		if text == anyText {
			return true
		}
		found = append(found, document{path: shown, text: text, start: positions.Position(e.Pos()).Line})
		return false
	})
	return found, nil
}

func exampleSkills(documents []document) ([]string, error) {
	i := slices.IndexFunc(documents, func(d document) bool { return d.path == skillsDocument })
	if i < 0 {
		return nil, fmt.Errorf("%s is missing", skillsDocument)
	}
	var names []string
	for _, m := range exampleSkill.FindAllStringSubmatch(documents[i].text, -1) {
		names = append(names, "/"+m[1])
	}
	return names, nil
}

func (d document) eachNamedCommand(visit func(line int, name string)) {
	fenced := false
	number := d.start - 1
	for line := range strings.Lines(d.text) {
		number++
		if fence.MatchString(line) {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for _, code := range inlineCode.FindAllStringSubmatch(line, -1) {
			if m := namedCommand.FindStringSubmatch(code[1]); m != nil {
				visit(number, m[1])
			}
		}
	}
}
