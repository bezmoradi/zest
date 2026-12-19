package domain

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
)

const shownCheckFiles = 10

var (
	buildFileNames = []string{
		"Makefile", "makefile", "GNUmakefile", "justfile", "Justfile", ".justfile",
		"Taskfile.yml", "Taskfile.yaml", "package.json", "pyproject.toml", "setup.cfg",
		"tox.ini", "pytest.ini", "noxfile.py", "conftest.py",
	}
	testFolderNames  = []string{"test", "tests", "__tests__"}
	scriptExtensions = []string{".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts"}
)

const workflowFolder = ".github/workflows/"

func ChangedCheckFiles(hooks []Hook, root string, changed []string) CheckFiles {
	named := map[string]bool{}
	for _, hook := range hooks {
		for _, arg := range hook.Command {
			for _, word := range strings.FieldsFunc(arg, commandWordBreak) {
				if p, ok := projectPath(root, word); ok {
					named[p] = true
				}
			}
		}
	}
	var files []string
	for _, p := range changed {
		if named[p] || isBuildFile(p) || isTestFile(p) {
			files = append(files, p)
		}
	}
	return CheckFiles{Hooks: len(hooks), Files: files}
}

type CheckFiles struct {
	Hooks int
	Files []string
}

func (c CheckFiles) Line() string {
	if len(c.Files) == 0 {
		return ""
	}
	subject, pronoun := "the turn_end hook", "it"
	if c.Hooks > 1 {
		subject, pronoun = "the turn_end hooks", "they"
	}
	shown := strings.Join(c.Files[:min(len(c.Files), shownCheckFiles)], ", ")
	if rest := len(c.Files) - shownCheckFiles; rest > 0 {
		shown += fmt.Sprintf(" and %d more", rest)
	}
	return fmt.Sprintf("%s ran after the model changed files %s may depend on: %s", subject, pronoun, shown)
}

func commandWordBreak(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(";|&<>()'\"`=,", r)
}

func projectPath(root, word string) (string, bool) {
	if path.IsAbs(word) {
		rest, ok := strings.CutPrefix(path.Clean(word), path.Clean(root)+"/")
		return rest, ok
	}
	p := path.Clean(word)
	return p, p != "." && !strings.HasPrefix(p, "../") && p != ".."
}

func isBuildFile(p string) bool {
	base := path.Base(p)
	return slices.Contains(buildFileNames, base) || path.Ext(base) == ".mk" || strings.HasPrefix(p, workflowFolder)
}

func isTestFile(p string) bool {
	base := path.Base(p)
	switch {
	case strings.HasSuffix(base, "_test.go"), strings.HasSuffix(base, "_test.py"):
		return true
	case strings.HasPrefix(base, "test_") && path.Ext(base) == ".py":
		return true
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	if slices.Contains(scriptExtensions, path.Ext(base)) && (path.Ext(stem) == ".test" || path.Ext(stem) == ".spec") {
		return true
	}
	folders := strings.Split(path.Dir(p), "/")
	return slices.ContainsFunc(folders, func(f string) bool { return slices.Contains(testFolderNames, f) })
}
