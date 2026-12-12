package edit

import (
	"path/filepath"
	"slices"
	"strings"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

const gitFileLimit = 4 << 10

var protectedNames = []string{
	".git", ".envrc", ".husky", ".vscode", ".idea",
	"Makefile", "GNUmakefile", "package.json", "pyproject.toml", "setup.py", "go.mod", ".pre-commit-config.yaml",
	"mise.toml", ".mise.toml", "conftest.py", "build.rs", "AGENTS.md", ".agents",
}

var protectedPairs = [][2]string{
	{".github", "workflows"},
	{".claude", "settings.json"},
	{".cargo", "config.toml"},
}

func protectedRel(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	last := parts[len(parts)-1]
	for i, part := range parts {
		for _, name := range protectedNames {
			if strings.EqualFold(part, name) {
				return true
			}
		}
		if i+1 == len(parts) {
			continue
		}
		for _, pair := range protectedPairs {
			if strings.EqualFold(part, pair[0]) && strings.EqualFold(parts[i+1], pair[1]) {
				return true
			}
		}
		if strings.EqualFold(part, ".venv") && strings.HasSuffix(strings.ToLower(last), ".pth") {
			return true
		}
	}
	return false
}

func (t *Tool) protected(loc execution.FileLocation) bool {
	rels := []string{loc.Rel}
	if loc.Resolved != "" && loc.Resolved != loc.Rel {
		rels = append(rels, loc.Resolved)
	}
	if slices.ContainsFunc(rels, protectedRel) {
		return true
	}
	for _, rel := range rels {
		for _, gitDir := range t.gitDirs(rel) {
			for _, edited := range rels {
				if within(edited, gitDir) {
					return true
				}
			}
		}
	}
	return false
}

func (t *Tool) guarded(loc execution.FileLocation) bool {
	for _, dir := range t.cfg.Guarded {
		g := t.cfg.Files.Locate(t.cfg.SessionRoot, filepath.Clean(dir))
		if !g.Inside {
			continue
		}
		for _, d := range []string{g.Rel, g.Resolved} {
			if d != "" && (within(loc.Rel, d) || within(loc.Resolved, d)) {
				return true
			}
		}
	}
	return false
}

func (t *Tool) gitDirs(rel string) []string {
	root := t.cfg.SessionRoot
	parts := strings.Split(filepath.ToSlash(rel), "/")
	var dirs []string
	for i := range parts {
		folder := filepath.Join(parts[:i]...)
		loc := t.cfg.Files.Locate(root, filepath.Join(root, folder, ".git"))
		if !loc.Inside {
			continue
		}
		state, err := t.cfg.Files.Read(loc, gitFileLimit)
		if err != nil || state.Kind != execution.FileRegular || state.TooLarge {
			continue
		}
		target, ok := gitDirLine(string(state.Content))
		if !ok {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(root, folder, target)
		}
		inner := t.cfg.Files.Locate(root, filepath.Join(target, "HEAD"))
		if !inner.Inside {
			continue
		}
		dirs = append(dirs, filepath.Dir(inner.Rel))
		if inner.Resolved != "" {
			dirs = append(dirs, filepath.Dir(inner.Resolved))
		}
	}
	return dirs
}

func gitDirLine(content string) (string, bool) {
	line, _, _ := strings.Cut(content, "\n")
	line = strings.TrimSuffix(line, "\r")
	rest, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return "", false
	}
	target := strings.TrimSpace(rest)
	return target, target != ""
}

func within(path, dir string) bool {
	p, d := strings.ToLower(filepath.ToSlash(path)), strings.ToLower(filepath.ToSlash(dir))
	return d == "." || p == d || strings.HasPrefix(p, d+"/")
}
