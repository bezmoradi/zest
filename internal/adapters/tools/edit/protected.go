package edit

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const gitFileLimit = 4 << 10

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

func protectedRel(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	last := permission.FoldName(parts[len(parts)-1])
	for i, part := range parts {
		for _, name := range protectedNames {
			if permission.SameName(part, name) {
				return true
			}
		}
		if i+1 == len(parts) {
			continue
		}
		for _, pair := range protectedPairs {
			if permission.SameName(part, pair[0]) && permission.SameName(parts[i+1], pair[1]) {
				return true
			}
		}
		if permission.SameName(part, ".venv") && strings.HasSuffix(last, ".pth") {
			return true
		}
	}
	return false
}

func (t *Tool) protected(loc execution.FileLocation) (bool, error) {
	rels := []string{loc.Rel}
	if loc.Resolved != "" && loc.Resolved != loc.Rel {
		rels = append(rels, loc.Resolved)
	}
	if slices.ContainsFunc(rels, protectedRel) {
		return true, nil
	}
	for _, rel := range rels {
		inside, err := t.insideGitDir(rel)
		if err != nil || inside {
			return inside, err
		}
		dirs, err := t.gitDirs(rel)
		if err != nil {
			return false, err
		}
		for _, gitDir := range dirs {
			for _, edited := range rels {
				if within(edited, gitDir) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func (t *Tool) inAny(loc execution.FileLocation, dirs []string) (bool, error) {
	realRoot, err := filepath.EvalSymlinks(t.cfg.SessionRoot)
	if err != nil {
		return false, fmt.Errorf("resolving the session root: %w", err)
	}
	edited := []string{loc.Path, filepath.Join(realRoot, loc.Resolved)}
	for _, dir := range dirs {
		if slices.ContainsFunc(edited, func(p string) bool { return within(p, filepath.Clean(dir)) }) {
			return true, nil
		}
		g, err := t.cfg.Files.Locate(t.cfg.SessionRoot, filepath.Clean(dir))
		if err != nil {
			return false, err
		}
		if !g.Inside {
			continue
		}
		for _, d := range []string{g.Rel, g.Resolved} {
			if d != "" && (within(loc.Rel, d) || within(loc.Resolved, d)) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (t *Tool) gitDirs(rel string) ([]string, error) {
	root := t.cfg.SessionRoot
	parts := strings.Split(filepath.ToSlash(rel), "/")
	var dirs []string
	for i := range parts {
		folder := filepath.Join(parts[:i]...)
		loc, err := t.cfg.Files.Locate(root, filepath.Join(root, folder, ".git"))
		if err != nil {
			return nil, err
		}
		if !loc.Inside {
			continue
		}
		state, err := t.cfg.Files.Read(loc, gitFileLimit)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", loc.Rel, err)
		}
		if state.Kind != execution.FileRegular || state.TooLarge {
			continue
		}
		target, ok := gitDirLine(string(state.Content))
		if !ok {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(root, folder, target)
		}
		inner, err := t.cfg.Files.Locate(root, filepath.Join(target, "HEAD"))
		if err != nil {
			return nil, err
		}
		if !inner.Inside {
			continue
		}
		dirs = append(dirs, filepath.Dir(inner.Rel))
		if inner.Resolved != "" {
			dirs = append(dirs, filepath.Dir(inner.Resolved))
		}
	}
	return dirs, nil
}

func (t *Tool) insideGitDir(rel string) (bool, error) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i := range parts {
		folder := filepath.Join(t.cfg.SessionRoot, filepath.Join(parts[:i]...))
		found, err := t.isGitDir(folder)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

func (t *Tool) isGitDir(folder string) (bool, error) {
	head, err := t.state(filepath.Join(folder, "HEAD"))
	if err != nil || head.Kind != execution.FileRegular {
		return false, err
	}
	for _, name := range []string{"objects", "refs"} {
		inner, err := t.state(filepath.Join(folder, name))
		if err != nil || inner.Kind == execution.FileMissing {
			return false, err
		}
	}
	return true, nil
}

func (t *Tool) state(path string) (execution.FileState, error) {
	loc, err := t.cfg.Files.Locate(t.cfg.SessionRoot, path)
	if err != nil {
		return execution.FileState{}, err
	}
	if !loc.Inside {
		return execution.FileState{Kind: execution.FileMissing}, nil
	}
	state, err := t.cfg.Files.Read(loc, 0)
	if err != nil {
		return execution.FileState{}, fmt.Errorf("reading %s: %w", loc.Rel, err)
	}
	return state, nil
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
