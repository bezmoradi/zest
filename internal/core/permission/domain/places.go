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
	Agents    []string
	Config    ConfigFiles
	Respelled func(path string, folders []string) (string, bool)
	Real      func(path string) string
}

func (p Places) Spellings(paths ...string) []string {
	known := append(slices.Clone(p.Own), p.Home)
	for _, path := range paths {
		if below, found := p.respelled(path, known); found && !slices.Contains(paths, below) {
			paths = append(paths, below)
		}
	}
	return paths
}

func (p Places) respelled(path string, folders []string) (string, bool) {
	if p.Respelled == nil || !filepath.IsAbs(path) {
		return "", false
	}
	return p.Respelled(path, folders)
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

func (p Places) EditAsks(edit EditChange) string {
	if slices.ContainsFunc(p.Spellings(edit.Path, edit.Target), p.OwnFolder) {
		return changesOwnSettings
	}
	return ""
}

func (p Places) ExtensionWriteAsks(edit EditChange) string {
	paths := p.Spellings(edit.Path, edit.Target)
	why := ""
	switch {
	case p.EditAsks(edit) != "":
		return AsksBecause(changesOwnSettings)
	case edit.Location == LocationProtected, slices.ContainsFunc(paths, inRepositoryFolder):
		why = AsksProtected
	case slices.ContainsFunc(paths, func(path string) bool { return homeSettings(path, p.Home) }):
		why = AsksHomeSettings
	case slices.ContainsFunc(paths, SecretName):
		why = AsksSecret
	case edit.ReadOnly:
		return AsksReadOnly
	}
	if why != "" && edit.ReadOnly {
		why += detailSeparator + readOnlyFile
	}
	return why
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
