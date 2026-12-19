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

var (
	startLaterPairs = [][2]string{
		{"Library", "LaunchAgents"},
		{"Library", "LaunchDaemons"},
		{"Library", "StartupItems"},
	}
	systemSettingFolders = []string{"/etc", "/private/etc", "/var/spool/cron", "/var/at", "/private/var/at", "/usr/lib/cron", "/Library/LaunchAgents", "/Library/LaunchDaemons"}
	homeSettingFolders   = []string{"Library/Application Support", "Library/Preferences", "Library/LaunchAgents"}
	codeAtStartFolders   = []string{"site-packages", "dist-packages"}
)

type Places struct {
	Home     string
	PathDirs []string
	Own      []string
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

func (p Places) Sensitive(path string) bool {
	if path == "" {
		return false
	}
	if p.Home == "" {
		return true
	}
	path = filepath.Clean(path)
	if SecretName(path) || ProtectedRel(path) || p.own(path) {
		return true
	}
	if p.Home != "" && within(path, p.Home) {
		rel, err := filepath.Rel(FoldName(filepath.Clean(p.Home)), FoldName(path))
		if err == nil && rel != "." && strings.HasPrefix(rel, ".") {
			return true
		}
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i := range len(parts) - 1 {
		if pairAt(parts, i, startLaterPairs) {
			return true
		}
	}
	if slices.ContainsFunc(parts[:len(parts)-1], func(part string) bool {
		return slices.ContainsFunc(codeAtStartFolders, func(name string) bool { return SameName(part, name) })
	}) {
		return true
	}
	if slices.ContainsFunc(homeSettingFolders, func(folder string) bool { return within(path, filepath.Join(p.Home, folder)) }) {
		return true
	}
	if slices.ContainsFunc(systemSettingFolders, func(folder string) bool { return within(path, folder) }) {
		return true
	}
	return slices.ContainsFunc(p.PathDirs, func(dir string) bool {
		return dir != "" && filepath.IsAbs(dir) && within(path, dir)
	})
}

func (p Places) own(path string) bool {
	return slices.ContainsFunc(p.Own, func(folder string) bool { return within(path, folder) })
}

func (p Places) Holds(path string) bool {
	if p.Sensitive(path) {
		return true
	}
	bases := slices.Concat([]string{p.Home}, systemSettingFolders, p.PathDirs, p.Own)
	for _, folder := range homeSettingFolders {
		bases = append(bases, filepath.Join(p.Home, folder))
	}
	return slices.ContainsFunc(bases, func(base string) bool { return base != "" && within(base, path) })
}

func (p Places) WriteHold(path, root, realRoot string, tree bool) string {
	for _, r := range []string{root, realRoot} {
		if r == "" || !within(path, r) {
			continue
		}
		rel, err := filepath.Rel(FoldName(filepath.Clean(r)), FoldName(filepath.Clean(path)))
		switch {
		case err == nil && ProtectedRel(rel):
			return HoldWriteProtected
		case p.own(path):
			return HoldOwnFiles
		case SecretName(path):
			return HoldSecretWord
		}
		return ""
	}
	if p.Sensitive(path) || tree && p.Holds(path) {
		return HoldWriteSensitive
	}
	return ""
}

func (p Places) PassedHold(path, root, realRoot string) string {
	for _, r := range []string{root, realRoot} {
		if r != "" && within(path, r) {
			return ""
		}
	}
	if p.Sensitive(path) {
		return HoldPassesSensitive
	}
	return ""
}

func (p Places) LinkHold(target, root, realRoot string, hard bool) string {
	for _, r := range []string{root, realRoot} {
		if r == "" || !within(target, r) {
			continue
		}
		rel, err := filepath.Rel(FoldName(filepath.Clean(r)), FoldName(filepath.Clean(target)))
		if err == nil && ProtectedRel(rel) || SecretName(target) || p.own(target) {
			return HoldLink
		}
		return ""
	}
	if hard || p.Holds(target) {
		return HoldLink
	}
	return ""
}
