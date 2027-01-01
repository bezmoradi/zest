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
	Program   []string
	Agents    []string
	Originals []string
	Config    ConfigFiles

	IsRepository func(folder string) bool
	OwnsFolder   func(folder string) bool
	TooLong      func(path string) bool
	Respelled    func(path string, folders []string) (string, bool)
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

type respelledFolder struct {
	path       string
	holdsKnown bool
}

func (p Places) onDisk(realPath func(path string) (string, bool)) func(path string) (string, bool) {
	if realPath == nil {
		return nil
	}
	var known, parents []string
	folders, answers := map[string]respelledFolder{}, map[string]string{}
	places := slices.Concat(p.Own, p.Program, p.Agents, []string{p.Home})
	spelled := func(path string) string {
		answer, seen := answers[path]
		if !seen {
			answer = path
			if below, found := p.respelled(path, known); found {
				answer = below
			}
			answers[path] = answer
		}
		return answer
	}
	return func(path string) (string, bool) {
		real, ok := realPath(path)
		if !ok {
			return real, false
		}
		for ; len(places) > 0; places = places[1:] {
			if at, ok := realPath(places[0]); ok && filepath.IsAbs(at) {
				known, parents = append(known, at), append(parents, filepath.Dir(at))
			}
		}
		parent, name := filepath.Dir(real), filepath.Base(real)
		folder, seen := folders[parent]
		if !seen {
			holder, held := p.respelled(parent, parents)
			folder = respelledFolder{path: spelled(parent), holdsKnown: held && slices.Contains(parents, holder)}
			folders[parent] = folder
		}
		if folder.holdsKnown {
			return spelled(real), true
		}
		return filepath.Join(folder.path, name), true
	}
}

func (p Places) OwnFolder(path string) bool {
	return path != "" && filepath.IsAbs(path) && slices.ContainsFunc(p.Own, func(dir string) bool { return within(path, dir) })
}

func (p Places) touchOwn(path string) bool {
	return p.OwnFolder(path) || slices.ContainsFunc(p.Own, func(dir string) bool { return within(dir, path) })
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
