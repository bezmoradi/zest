package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

var protectedNames = []string{
	".git", ".envrc", ".husky", ".vscode", ".idea",
	"Makefile", "GNUmakefile", "package.json", "pyproject.toml", "setup.py", "go.mod", ".pre-commit-config.yaml",
	"mise.toml", ".mise.toml", "conftest.py", "build.rs", "AGENTS.md", "CLAUDE.md", "AGENTS.local.md", "CLAUDE.local.md", ".agents",
	".npmrc", ".yarnrc.yml", "justfile", "noxfile.py", "tox.ini", "Rakefile", "build.gradle", "build.gradle.kts", "pom.xml",
}

var protectedPairs = [][2]string{
	{".github", "workflows"},
	{".claude", "settings.json"},
	{".claude", "settings.local.json"},
	{".cargo", "config.toml"},
	{".cargo", "config"},
}

type Places struct {
	Home      string
	Own       []string
	Originals []string
	Config    ConfigFiles
}

func (p Places) OwnFolder(path string) bool {
	return path != "" && filepath.IsAbs(path) && slices.ContainsFunc(p.Own, func(dir string) bool { return within(path, dir) })
}

func ProtectedRel(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	last := FoldName(parts[len(parts)-1])
	for i, part := range parts {
		if slices.ContainsFunc(protectedNames, func(name string) bool { return SameName(part, name) }) {
			return true
		}
		if i+1 == len(parts) {
			continue
		}
		if pairAt(parts, i, protectedPairs) {
			return true
		}
		if SameName(part, ".venv") && strings.HasSuffix(last, ".pth") {
			return true
		}
	}
	return false
}

func pairAt(parts []string, i int, pairs [][2]string) bool {
	return slices.ContainsFunc(pairs, func(pair [2]string) bool {
		return SameName(parts[i], pair[0]) && SameName(parts[i+1], pair[1])
	})
}

func ExtensionInside(roots []string, paths ...string) bool {
	for _, path := range paths {
		if path != "" && !slices.ContainsFunc(roots, func(root string) bool { return root != "" && within(path, root) }) {
			return false
		}
	}
	return true
}

func ExtensionWriteLocation(roots, gitDirs []string, paths ...string) Location {
	if !ExtensionInside(roots, paths...) {
		return LocationOutside
	}
	if InsideGitDir(gitDirs, paths...) {
		return LocationProtected
	}
	for _, path := range paths {
		for _, root := range roots {
			if root == "" || path == "" || !within(path, root) {
				continue
			}
			if rel, err := filepath.Rel(root, path); err == nil && rel != "." && ProtectedRel(rel) {
				return LocationProtected
			}
		}
	}
	return LocationInside
}
