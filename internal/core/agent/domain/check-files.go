package domain

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const shownCheckFiles = 10

var (
	buildFileNames = []string{
		"Makefile", "GNUmakefile", "justfile", ".justfile",
		"Taskfile.yml", "Taskfile.yaml", "package.json", "pyproject.toml", "setup.cfg",
		"tox.ini", "pytest.ini", "noxfile.py", "conftest.py",
		"Cargo.toml", "pom.xml", "build.gradle", "build.gradle.kts", "CMakeLists.txt", "Rakefile",
	}
	testFolderNames  = []string{"test", "tests", "__tests__"}
	scriptExtensions = []string{".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts"}
)

const workflowFolder = ".github/workflows/"

func ChangedCheckFiles(hooks []Hook, rootSpellings []string, changed []string) CheckFiles {
	named := map[string]bool{}
	for _, word := range commandWords(hooks) {
		if p, ok := projectPath(rootSpellings, word); ok {
			named[permission.FoldName(p)] = true
		}
	}
	var files []string
	for _, p := range changed {
		if named[permission.FoldName(p)] || isCheckFile(p) {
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
	return fmt.Sprintf("%s ran after the model changed files %s may depend on: %s", subject, pronoun, FirstNamed(c.Files, shownCheckFiles))
}

func AbsoluteCommandPaths(hooks []Hook) []string {
	var paths []string
	for _, word := range commandWords(hooks) {
		if path.IsAbs(word) {
			paths = append(paths, path.Clean(word))
		}
	}
	return paths
}

func commandWords(hooks []Hook) []string {
	var words []string
	for _, hook := range hooks {
		for _, arg := range hook.Command {
			words = append(words, strings.FieldsFunc(arg, commandWordBreak)...)
		}
	}
	return words
}

func commandWordBreak(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(";|&<>()'\"`=,", r)
}

func projectPath(rootSpellings []string, word string) (string, bool) {
	if path.IsAbs(word) {
		folded := permission.FoldName(path.Clean(word))
		for _, root := range rootSpellings {
			if rest, ok := strings.CutPrefix(folded, strings.TrimSuffix(permission.FoldName(path.Clean(root)), "/")+"/"); ok && rest != "" {
				return rest, true
			}
		}
		return "", false
	}
	p := path.Clean(word)
	return p, p != "." && !strings.HasPrefix(p, "../") && p != ".."
}

func isCheckFile(p string) bool {
	return isBuildFile(p) || isTestFile(p)
}

func isBuildFile(p string) bool {
	folded := permission.FoldName(p)
	base := path.Base(folded)
	return slices.ContainsFunc(buildFileNames, func(name string) bool { return permission.FoldName(name) == base }) ||
		path.Ext(base) == ".mk" || strings.HasPrefix(folded, workflowFolder)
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
