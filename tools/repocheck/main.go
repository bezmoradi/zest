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
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: repocheck comments <root> < file-list | repocheck tags <dir> | repocheck pins <root> | repocheck required <root> | repocheck timing <root> | repocheck changelog <root> | repocheck instructions <root> <max-bytes> | repocheck settings <root> | repocheck schemas <root> | repocheck wasm <dir>")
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
	case "required":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck required <root>")
			os.Exit(2)
		}
		problems, err = checkRequired(os.Args[2])
	case "timing":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck timing <root>")
			os.Exit(2)
		}
		problems, err = checkTiming(os.Args[2])
	case "changelog":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck changelog <root>")
			os.Exit(2)
		}
		problems, err = checkChangelog(os.Args[2])
	case "settings":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck settings <root>")
			os.Exit(2)
		}
		problems, err = checkSettings(os.Args[2])
	case "schemas":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck schemas <root>")
			os.Exit(2)
		}
		problems, err = checkSchemas(os.Args[2])
	case "wasm":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: repocheck wasm <dir>")
			os.Exit(2)
		}
		problems, err = checkWasm(os.Args[2])
	case "instructions":
		if len(os.Args) != 4 {
			fmt.Fprintln(os.Stderr, "usage: repocheck instructions <root> <max-bytes>")
			os.Exit(2)
		}
		max, convErr := strconv.Atoi(os.Args[3])
		if convErr != nil || max <= 0 {
			fmt.Fprintf(os.Stderr, "repocheck instructions: max-bytes %q isn't a positive whole number\n", os.Args[3])
			os.Exit(2)
		}
		problems, err = checkInstructions(os.Args[2], max)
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
		check, known := commentCheck(path)
		if known && check == nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if !known {
			problems = append(problems, fmt.Sprintf("%s: the comment check doesn't know this file type; list it in commentCheck in tools/repocheck/main.go, as a format to check or one that can't carry comments", path))
			continue
		}
		problems = append(problems, check(path, data)...)
		checked++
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

type hashSyntax struct {
	quotes     string
	escapes    string
	markers    string
	anywhere   bool
	wordBreaks string
	backslash  bool
}

var (
	plainSyntax     = hashSyntax{markers: "#"}
	yamlSyntax      = hashSyntax{quotes: `"'`, escapes: `"`, markers: "#"}
	tomlSyntax      = hashSyntax{quotes: `"'`, escapes: `"`, markers: "#", anywhere: true}
	awkSyntax       = hashSyntax{quotes: `"`, escapes: `"`, markers: "#", anywhere: true}
	gitConfigSyntax = hashSyntax{quotes: `"`, escapes: `"`, markers: "#;", anywhere: true}
	shellSyntax     = hashSyntax{quotes: `"'`, escapes: `"`, markers: "#", wordBreaks: ";&|()<>", backslash: true}
	makeSyntax      = hashSyntax{markers: "#", anywhere: true, backslash: true}
)

func commentCheck(path string) (func(string, []byte) []string, bool) {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	switch {
	case ext == ".go":
		return goComments, true
	case ext == ".md":
		return markdownComments, true
	case ext == ".awk":
		return awkSyntax.comments, true
	case ext == ".yml", ext == ".yaml":
		return yamlSyntax.comments, true
	case ext == ".toml":
		return tomlSyntax.comments, true
	case base == ".gitmodules", base == ".lfsconfig":
		return gitConfigSyntax.comments, true
	case base == "Makefile":
		return makefileComments, true
	case ext == ".sh", base == "pre-commit", base == "pre-push", strings.HasPrefix(base, "Dockerfile"):
		return shellSyntax.comments, true
	case base == ".gitignore", base == ".dockerignore", base == "CODEOWNERS", base == ".gitattributes":
		return plainSyntax.comments, true
	case ext == ".json", ext == ".mod", ext == ".sum", ext == ".gz", base == "LICENSE", base == "SHA256SUMS":
		return nil, true
	}
	return nil, false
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
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT && !isGoDirective(lit) {
			problems = append(problems, fmt.Sprintf("%s: comment", fset.Position(pos)))
		}
	}
	return problems
}

func isGoDirective(comment string) bool {
	name, found := strings.CutPrefix(comment, "//go:")
	if !found || name == "" {
		return false
	}
	c := name[0]
	return 'a' <= c && c <= 'z' || '0' <= c && c <= '9'
}

func (s hashSyntax) comments(path string, data []byte) []string {
	return scanLines(path, data, func(string) hashSyntax { return s })
}

func makefileComments(path string, data []byte) []string {
	return scanLines(path, data, func(line string) hashSyntax {
		if strings.HasPrefix(line, "\t") {
			return shellSyntax
		}
		return makeSyntax
	})
}

func scanLines(path string, data []byte, syntaxFor func(string) hashSyntax) []string {
	var problems []string
	for i, line := range strings.Split(string(data), "\n") {
		if i == 0 && strings.HasPrefix(line, "#!") {
			continue
		}
		if col := syntaxFor(line).scan(line); col >= 0 {
			problems = append(problems, fmt.Sprintf("%s:%d:%d: comment", path, i+1, col+1))
		}
	}
	return problems
}

func (s hashSyntax) scan(line string) int {
	var quote byte
	wordStart := true
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote == 0 && s.backslash && c == '\\':
			i++
			wordStart = false
			continue
		case quote != 0:
			if c == '\\' && strings.IndexByte(s.escapes, quote) >= 0 {
				i++
			} else if c == quote {
				quote = 0
			}
		case strings.IndexByte(s.quotes, c) >= 0:
			quote = c
		case strings.IndexByte(s.markers, c) >= 0 && (s.anywhere || wordStart):
			return i
		}
		wordStart = quote == 0 && (c == ' ' || c == '\t' || strings.IndexByte(s.wordBreaks, c) >= 0)
	}
	return -1
}

func markdownComments(path string, data []byte) []string {
	var problems []string
	fence := ""
	for i, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if fence != "" {
			if run := leadingRun(trimmed, fence[0]); len(run) >= len(fence) && strings.TrimSpace(trimmed[len(run):]) == "" {
				fence = ""
			}
			continue
		}
		if run := leadingRun(trimmed, '`'); len(run) >= 3 && !strings.Contains(trimmed[len(run):], "`") {
			fence = run
			continue
		}
		if run := leadingRun(trimmed, '~'); len(run) >= 3 {
			fence = run
			continue
		}
		if col := htmlCommentColumn(line); col >= 0 {
			problems = append(problems, fmt.Sprintf("%s:%d:%d: comment", path, i+1, col+1))
		}
	}
	return problems
}

func htmlCommentColumn(line string) int {
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\':
			i++
		case line[i] == '`':
			run := leadingRun(line[i:], '`')
			i += len(run) - 1
			if end := closingRun(line[i+1:], run); end >= 0 {
				i += end + len(run)
			}
		case strings.HasPrefix(line[i:], "<!--"):
			return i
		}
	}
	return -1
}

func leadingRun(s string, c byte) string {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return s[:n]
}

func closingRun(s, run string) int {
	for j := 0; j < len(s); {
		if s[j] != '`' {
			j++
			continue
		}
		r := leadingRun(s[j:], '`')
		if len(r) == len(run) {
			return j
		}
		j += len(r)
	}
	return -1
}

var wireImports = []string{"encoding/json", "encoding/json/v2", "encoding/json/jsontext", "encoding/xml", "encoding/gob", "reflect"}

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
		for _, imp := range file.Imports {
			if p := strings.Trim(imp.Path.Value, `"`); slices.Contains(wireImports, p) {
				problems = append(problems, fmt.Sprintf("%s: imports %s, which decodes or encodes a wire format", fset.Position(imp.Pos()), p))
			}
		}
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
	actionSHA     = regexp.MustCompile(`@([0-9a-f]{40})\b`)
	sha256Hex     = regexp.MustCompile(`\b([0-9a-f]{64})\b`)
	scriptVersion = regexp.MustCompile(`(?m)^[a-z_]+_version=(\S+)$`)
)

func filesNamed(dir, pattern string) ([]string, error) {
	names, err := fs.Glob(os.DirFS(dir), pattern)
	for i, name := range names {
		names[i] = filepath.Join(dir, name)
	}
	return names, err
}

func checkPins(root string) ([]string, error) {
	doc, err := os.ReadFile(filepath.Join(root, "docs", "development.md"))
	if err != nil {
		return nil, err
	}
	workflows, err := filesNamed(filepath.Join(root, ".github", "workflows"), "*.yml")
	if err != nil {
		return nil, err
	}
	sources := map[string][]*regexp.Regexp{}
	for _, w := range workflows {
		sources[w] = []*regexp.Regexp{actionSHA, sha256Hex}
	}
	scripts, err := filesNamed(filepath.Join(root, "scripts"), "*.sh")
	if err != nil {
		return nil, err
	}
	for _, s := range scripts {
		sources[s] = []*regexp.Regexp{scriptVersion, sha256Hex}
	}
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

var (
	declaredVersion = regexp.MustCompile(`(?m)^const VERSION = "v([^"]+)"$`)
	releaseHeading  = regexp.MustCompile(`^## ([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?) \(([0-9]{4}-[0-9]{2}-[0-9]{2})\)$`)
)

const (
	changelogFile    = "CHANGELOG.md"
	changelogTitle   = "# Changelog"
	unreleased       = "## Unreleased"
	breakingMarker   = "**Breaking:**"
	breakingBullet   = "- " + breakingMarker + " "
	versionSourceRel = "cmd/zest/version.go"
)

func checkChangelog(root string) ([]string, error) {
	source, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(versionSourceRel)))
	if err != nil {
		return nil, err
	}
	m := declaredVersion.FindSubmatch(source)
	if m == nil {
		return nil, fmt.Errorf("%s declares no VERSION like const VERSION = \"vX.Y.Z\"", versionSourceRel)
	}
	version := string(m[1])
	data, err := os.ReadFile(filepath.Join(root, changelogFile))
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var problems []string
	add := func(line int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s:%d: %s", changelogFile, line, fmt.Sprintf(format, args...)))
	}
	if lines[0] != changelogTitle {
		add(1, "the first line must be %q", changelogTitle)
	}
	type section struct {
		heading string
		line    int
		entries int
	}
	var sections []*section
	seen := map[string]int{}
	for i, line := range lines {
		n := i + 1
		if len(sections) > 0 && strings.Contains(line, breakingMarker) && !strings.HasPrefix(line, breakingBullet) {
			add(n, "%s may only start an entry, as %q", breakingMarker, breakingBullet+"…")
		}
		if strings.HasPrefix(line, "- ") {
			if len(sections) == 0 {
				add(n, "an entry stands above the first heading, where the release notes don't take it")
				continue
			}
			sections[len(sections)-1].entries++
		}
		if !strings.HasPrefix(line, "## ") {
			continue
		}
		sections = append(sections, &section{heading: line, line: n})
		if line == unreleased {
			if len(sections) != 1 {
				add(n, "%q must be the first section, above every release", unreleased)
			}
			continue
		}
		r := releaseHeading.FindStringSubmatch(line)
		if r == nil {
			add(n, "a release heading must read \"## X.Y.Z (YYYY-MM-DD)\", or be %q", unreleased)
			continue
		}
		if _, err := time.Parse(time.DateOnly, r[2]); err != nil {
			add(n, "%s isn't a real date", r[2])
		}
		if first, dup := seen[r[1]]; dup {
			add(n, "%s already has a section at line %d", r[1], first)
		}
		seen[r[1]] = n
	}
	newest := ""
	for _, s := range sections {
		if s.entries == 0 {
			add(s.line, "%q has no entry; each entry is a line starting \"- \"", s.heading)
		}
		if newest == "" {
			if r := releaseHeading.FindStringSubmatch(s.heading); r != nil {
				newest = r[1]
				if newest != version {
					add(s.line, "the newest release is %s, but %s declares v%s; add its section, or move the Unreleased entries under \"## %s (YYYY-MM-DD)\" when VERSION is raised", newest, versionSourceRel, version, version)
				}
			}
		}
	}
	if newest == "" {
		add(1, "no release section; the newest must be \"## %s (YYYY-MM-DD)\", the version %s declares", version, versionSourceRel)
	}
	fmt.Fprintf(os.Stderr, "repocheck changelog: %d section(s) checked against v%s\n", len(sections), version)
	return problems, nil
}

const (
	rootInstructions = "CLAUDE.md"
	rulesDir         = ".claude/rules"
)

var ruleLink = regexp.MustCompile(`\]\((\.claude/rules/[^)#\s]+)\)`)

func checkInstructions(root string, max int) ([]string, error) {
	var problems []string
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), "AGENTS.md") {
			problems = append(problems, fmt.Sprintf("%s: remove it; the rules are in %s and %s/, and a second file would split them", e.Name(), rootInstructions, rulesDir))
		}
	}
	data, err := os.ReadFile(filepath.Join(root, rootInstructions))
	if err != nil {
		return nil, err
	}
	if len(data) > max {
		problems = append(problems, fmt.Sprintf("%s: %d bytes, over its budget of %d (instructions_max_bytes in scripts/lint.sh); move scoped rules to %s/ or a folder's own CLAUDE.md", rootInstructions, len(data), max, rulesDir))
	}
	linked := map[string]bool{}
	for _, m := range ruleLink.FindAllStringSubmatch(string(data), -1) {
		linked[m[1]] = true
	}
	for l := range linked {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(l))); err != nil {
			problems = append(problems, fmt.Sprintf("%s: links %s, which doesn't exist", rootInstructions, l))
		}
	}
	rules, err := filesNamed(filepath.Join(root, filepath.FromSlash(rulesDir)), "*.md")
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return nil, fmt.Errorf("no rule file found in %s", rulesDir)
	}
	for _, path := range rules {
		rel := rulesDir + "/" + filepath.Base(path)
		if !linked[rel] {
			problems = append(problems, fmt.Sprintf("%s: %s doesn't link it; add a row to its table", rel, rootInstructions))
		}
		globs, frontProblems, err := ruleGlobs(path)
		if err != nil {
			return nil, err
		}
		for _, p := range frontProblems {
			problems = append(problems, rel+": "+p)
		}
		for _, g := range globs {
			out, err := exec.Command("git", "-C", root, "ls-files", "--cached", "--others", "--exclude-standard", "--", ":(glob)"+g).Output()
			if err != nil {
				return nil, fmt.Errorf("git ls-files for %s: %w", g, err)
			}
			if strings.TrimSpace(string(out)) == "" {
				problems = append(problems, fmt.Sprintf("%s: the glob %q matches no file, so the rule would never load", rel, g))
			}
		}
	}
	sort.Strings(problems)
	fmt.Fprintf(os.Stderr, "repocheck instructions: %s is %d of %d bytes; %d rule file(s) checked\n", rootInstructions, len(data), max, len(rules))
	return problems, nil
}

var quotedGlob = regexp.MustCompile(`^[ \t]+- "([^"]+)"[ \t]*$`)

func ruleGlobs(path string) ([]string, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	lines := strings.Split(string(data), "\n")
	if lines[0] != "---" {
		return nil, []string{"doesn't start with a --- frontmatter line, so Claude Code would load it at every start"}, nil
	}
	var globs, problems []string
	inPaths, sawPaths := false, false
	for _, line := range lines[1:] {
		if line == "---" {
			switch {
			case !sawPaths:
				problems = append(problems, "its frontmatter has no paths: list, so Claude Code would load it at every start")
			case len(globs) == 0:
				problems = append(problems, "its paths: list has no globs")
			}
			return globs, problems, nil
		}
		if strings.TrimRight(line, " \t") == "paths:" {
			inPaths, sawPaths = true, true
			continue
		}
		if inPaths && strings.HasPrefix(strings.TrimLeft(line, " \t"), "-") {
			if m := quotedGlob.FindStringSubmatch(line); m != nil {
				globs = append(globs, m[1])
			} else {
				problems = append(problems, fmt.Sprintf("a paths: entry that isn't one double-quoted glob: %s", line))
			}
			continue
		}
		inPaths = false
	}
	return nil, []string{"its frontmatter has no closing --- line"}, nil
}
