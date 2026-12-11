package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: repocheck comments <root> < file-list | repocheck tags <dir> | repocheck pins <root>")
		os.Exit(2)
	}
	var problems []string
	var err error
	switch os.Args[1] {
	case "comments":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck comments <root> < file-list")
			os.Exit(2)
		}
		problems, err = checkComments(os.Args[2], os.Stdin)
	case "tags":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck tags <dir>")
			os.Exit(2)
		}
		problems, err = checkTags(os.Args[2])
	case "pins":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck pins <root>")
			os.Exit(2)
		}
		problems, err = checkPins(os.Args[2])
	default:
		fmt.Fprintf(os.Stderr, "repocheck: unknown check %q\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		fmt.Fprintf(os.Stderr, "repocheck %s: %d problem(s)\n", os.Args[1], len(problems))
		os.Exit(1)
	}
}

func checkComments(root string, list io.Reader) ([]string, error) {
	var problems []string
	checked := 0
	lines := bufio.NewScanner(list)
	for lines.Scan() {
		path := strings.TrimSpace(lines.Text())
		if path == "" {
			continue
		}
		kind := commentKind(path)
		if kind == kindNone {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		checked++
		if kind == kindGo {
			problems = append(problems, goComments(path, data)...)
		} else {
			problems = append(problems, hashComments(path, data, kind == kindQuoted)...)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	if checked == 0 {
		return nil, fmt.Errorf("no file was checked")
	}
	fmt.Fprintf(os.Stderr, "repocheck comments: %d file(s) checked\n", checked)
	return problems, nil
}

type kind int

const (
	kindNone kind = iota
	kindGo
	kindHash
	kindQuoted
)

func commentKind(path string) kind {
	base := filepath.Base(path)
	switch {
	case strings.HasSuffix(base, ".go"):
		return kindGo
	case base == "Makefile", base == ".gitignore", base == ".dockerignore", strings.HasPrefix(base, "Dockerfile"), strings.HasSuffix(base, ".sh"):
		return kindHash
	case strings.HasSuffix(base, ".yml"), strings.HasSuffix(base, ".yaml"), strings.HasSuffix(base, ".toml"):
		return kindQuoted
	}
	return kindNone
}

func goComments(path string, data []byte) []string {
	var problems []string
	fset := token.NewFileSet()
	file := fset.AddFile(path, -1, len(data))
	var s scanner.Scanner
	s.Init(file, data, func(pos token.Position, msg string) {
		problems = append(problems, fmt.Sprintf("%s: %s", pos, msg))
	}, scanner.ScanComments)
	for {
		pos, tok, _ := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT {
			problems = append(problems, fmt.Sprintf("%s: comment", fset.Position(pos)))
		}
	}
	return problems
}

func hashComments(path string, data []byte, quoted bool) []string {
	var problems []string
	for i, line := range strings.Split(string(data), "\n") {
		if i == 0 && strings.HasPrefix(line, "#!") {
			continue
		}
		if col := hashColumn(line, quoted); col >= 0 {
			problems = append(problems, fmt.Sprintf("%s:%d:%d: comment", path, i+1, col+1))
		}
	}
	return problems
}

func hashColumn(line string, quoted bool) int {
	var quote rune
	prevSpace := true
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case quoted && (r == '"' || r == '\''):
			quote = r
		case r == '#' && prevSpace:
			return i
		}
		prevSpace = r == ' ' || r == '\t'
	}
	return -1
}

func checkTags(dir string) ([]string, error) {
	var problems []string
	checked := 0
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		checked++
		ast.Inspect(file, func(n ast.Node) bool {
			if field, ok := n.(*ast.Field); ok && field.Tag != nil {
				problems = append(problems, fmt.Sprintf("%s: struct tag %s", fset.Position(field.Tag.Pos()), field.Tag.Value))
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if checked == 0 {
		return nil, fmt.Errorf("no Go file found under %s", dir)
	}
	fmt.Fprintf(os.Stderr, "repocheck tags: %d file(s) checked\n", checked)
	return problems, nil
}

var (
	actionSHA   = regexp.MustCompile(`@([0-9a-f]{40})\b`)
	sha256Hex   = regexp.MustCompile(`\b([0-9a-f]{64})\b`)
	makeVersion = regexp.MustCompile(`(?m)^[A-Z_]+_VERSION[ \t]*:=[ \t]*(\S+)`)
)

func checkPins(root string) ([]string, error) {
	doc, err := os.ReadFile(filepath.Join(root, "docs", "development.md"))
	if err != nil {
		return nil, err
	}
	workflows, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yml"))
	if err != nil {
		return nil, err
	}
	sources := map[string][]*regexp.Regexp{}
	for _, w := range workflows {
		sources[w] = []*regexp.Regexp{actionSHA, sha256Hex}
	}
	sources[filepath.Join(root, "Makefile")] = []*regexp.Regexp{makeVersion, sha256Hex}
	for _, f := range []string{
		filepath.Join("proctor", "environments", "image", "Dockerfile"),
		filepath.Join("proctor", "environments", "compose.yaml"),
		filepath.Join("configs", "configs.go"),
	} {
		sources[filepath.Join(root, f)] = []*regexp.Regexp{sha256Hex}
	}
	var problems []string
	pins := 0
	for path, patterns := range sources {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, re := range patterns {
			for _, m := range re.FindAllSubmatch(data, -1) {
				pin := string(m[1])
				if seen[pin] {
					continue
				}
				seen[pin] = true
				pins++
				if !strings.Contains(string(doc), pin) {
					problems = append(problems, fmt.Sprintf("%s: %s is pinned here but not listed in docs/development.md", rel, pin))
				}
			}
		}
	}
	if pins == 0 {
		return nil, fmt.Errorf("no pinned version found under %s", root)
	}
	sort.Strings(problems)
	fmt.Fprintf(os.Stderr, "repocheck pins: %d pin(s) checked\n", pins)
	return problems, nil
}
