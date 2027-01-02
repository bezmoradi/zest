package main

import (
	"bufio"
	"errors"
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

type repoCheck struct {
	name     string
	operands string
	count    int
	run      func(operands []string) ([]string, error)
}

var repoChecks = []repoCheck{
	{"comments", "<root> < file-list", 1, func(operands []string) ([]string, error) { return checkComments(operands[0], os.Stdin) }},
	{"tags", "<dir>", 1, onPath(checkTags)},
	{"pins", "<root>", 1, onPath(checkPins)},
	{"required", "<root>", 1, onPath(checkRequired)},
	{"timing", "<root>", 1, onPath(checkTiming)},
	{"changelog", "<root>", 1, onPath(checkChangelog)},
	{"instructions", "<root> <max-bytes>", 2, instructionsWithin},
	{"settings", "<root>", 1, onPath(checkSettings)},
	{"commands", "<root>", 1, onPath(checkCommands)},
	{"typed", "<root>", 1, onPath(checkTyped)},
	{"schemas", "<root>", 1, onPath(checkSchemas)},
	{"screens", "<root>", 1, onPath(checkScreens)},
	{"items", "<root>", 1, onPath(checkItems)},
	{"wasm", "<dir>", 1, onPath(checkWasm)},
	{"rules", "<root>", 1, onPath(countRules)},
	{"rules-all", "<root>", 1, onPath(listRules)},
	{"rules-new", "<root> <older-root>", 2, newRules},
}

func onPath(check func(path string) ([]string, error)) func([]string) ([]string, error) {
	return func(operands []string) ([]string, error) { return check(operands[0]) }
}

func instructionsWithin(operands []string) ([]string, error) {
	limit, err := strconv.Atoi(operands[1])
	if err != nil || limit <= 0 {
		return nil, fmt.Errorf("instructions: max-bytes %q isn't a positive whole number", operands[1])
	}
	return checkInstructions(operands[0], limit)
}

func (c repoCheck) usage() string {
	return "repocheck " + c.name + " " + c.operands
}

func main() {
	if len(os.Args) < 2 {
		var usages []string
		for _, c := range repoChecks {
			usages = append(usages, c.usage())
		}
		refuse("usage: " + strings.Join(usages, " | "))
	}
	name, operands := os.Args[1], os.Args[2:]
	at := slices.IndexFunc(repoChecks, func(c repoCheck) bool { return c.name == name })
	if at < 0 {
		refuse(fmt.Sprintf("repocheck: unknown check %q", name))
	}
	check := repoChecks[at]
	if len(operands) != check.count {
		refuse("usage: " + check.usage())
	}
	problems, err := check.run(operands)
	if err != nil {
		refuse(fmt.Sprintf("repocheck: %v", err))
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		fmt.Fprintf(os.Stderr, "repocheck %s: %d problem(s)\n", name, len(problems))
		os.Exit(1)
	}
}

func refuse(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(2)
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
		filepath.Join("proctor", "main", "environments", "image", "Dockerfile"),
		filepath.Join("proctor", "main", "environments", "compose.yaml"),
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
	releaseHeading = regexp.MustCompile(`^## ([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?) \(([0-9]{4}-[0-9]{2}-[0-9]{2})\)$`)
)

const (
	changelogFile  = "CHANGELOG.md"
	changelogTitle = "# Changelog"
	unreleased     = "## Unreleased"
	breakingMarker = "**Breaking:**"
	breakingBullet = "- " + breakingMarker + " "
)

func checkChangelog(root string) ([]string, error) {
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
	var above *release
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
		this, err := parseRelease(r[1])
		if err != nil {
			add(n, "%s: %v", r[1], err)
			continue
		}
		if above != nil && !above.follows(this) {
			add(above.line, "%s doesn't follow %s, the release below it: raise the patch, the minor or the major number by one and set those after it to 0", above.text, this.text)
		}
		this.line = n
		above = &this
	}
	newest := ""
	for _, s := range sections {
		if s.entries == 0 {
			add(s.line, "%q has no entry; each entry is a line starting \"- \"", s.heading)
		}
		if newest == "" {
			if r := releaseHeading.FindStringSubmatch(s.heading); r != nil {
				newest = r[1]
			}
		}
	}
	if newest == "" {
		add(1, "no release section, such as \"## X.Y.Z (YYYY-MM-DD)\"")
	}
	fmt.Fprintf(os.Stderr, "repocheck changelog: %d section(s) checked, the newest release is %s\n", len(sections), newest)
	return problems, nil
}

type release struct {
	text       string
	number     [3]int
	prerelease string
	line       int
}

func parseRelease(text string) (release, error) {
	r := release{text: text}
	core, prerelease, _ := strings.Cut(text, "-")
	r.prerelease = prerelease
	for i, part := range strings.Split(core, ".") {
		number, err := strconv.Atoi(part)
		if err != nil {
			return release{}, err
		}
		r.number[i] = number
	}
	return r, nil
}

func (r release) follows(older release) bool {
	if r.number == older.number {
		return older.prerelease != "" && r.prerelease != older.prerelease
	}
	for i := range older.number {
		next := older.number
		next[i]++
		clear(next[i+1:])
		if r.number == next {
			return true
		}
	}
	return false
}

const (
	instructionFile = "AGENTS.md"
	sharedRulesDir  = "docs/rules/"
)

var (
	markdownLink = regexp.MustCompile(`\]\(([^)#\s:]+\.md)\)`)
	oneToolsFile = regexp.MustCompile(`(?i)(^|/)(claude\.md|\.claude/rules/.*)$`)
)

func isInstructions(path string) bool {
	return filepath.Base(path) == instructionFile || strings.HasPrefix(path, sharedRulesDir) && strings.HasSuffix(path, ".md")
}

func checkInstructions(root string, max int) ([]string, error) {
	index, err := os.ReadFile(filepath.Join(root, instructionFile))
	if err != nil {
		return nil, err
	}
	var problems []string
	if len(index) > max {
		problems = append(problems, fmt.Sprintf("%s: %d bytes, over its budget of %d (instructions_max_bytes in scripts/lint.sh); move a rule to the %s of the narrowest folder it can be broken in, or to %s", instructionFile, len(index), max, instructionFile, sharedRulesDir))
	}
	linked := map[string]bool{}
	for _, m := range markdownLink.FindAllStringSubmatch(string(index), -1) {
		linked[m[1]] = true
	}
	for l := range linked {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(l))); err != nil {
			problems = append(problems, fmt.Sprintf("%s: links %s, which doesn't exist", instructionFile, l))
		}
	}
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	checked := 0
	for path := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path))); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		switch {
		case oneToolsFile.MatchString(path):
			problems = append(problems, fmt.Sprintf("%s: remove it; only some tools read it, and beside an %s it splits the rules. Rules go in the %s of the folder they apply to, or in %s", path, instructionFile, instructionFile, sharedRulesDir))
		case path == instructionFile:
			checked++
		case isInstructions(path):
			checked++
			if !linked[path] {
				problems = append(problems, fmt.Sprintf("%s: %s doesn't link it, so an agent that loads only that file can't find it; add a row to its table", path, instructionFile))
			}
		}
	}
	sort.Strings(problems)
	fmt.Fprintf(os.Stderr, "repocheck instructions: %s is %d of %d bytes; %d instruction file(s) checked\n", instructionFile, len(index), max, checked)
	return problems, nil
}
