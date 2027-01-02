package edit

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (t *Tool) protected(loc execution.FileLocation, realRoot string) (bool, error) {
	if permission.ProtectedRel(loc.Rel) || permission.ProtectedRel(loc.Resolved) {
		return true, nil
	}
	written, reached := filepath.Join(t.cfg.SessionRoot, loc.Rel), filepath.Join(realRoot, loc.Resolved)
	inside, err := besideGit(t.cfg.SessionRoot, loc.Rel, written, reached)
	if err != nil || inside {
		return inside, err
	}
	return besideGit(realRoot, loc.Resolved, written, reached)
}

func besideGit(root, rel string, edited ...string) (bool, error) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i := range parts {
		dirs, err := permission.GitFoldersAt(filepath.Join(root, filepath.Join(parts[:i]...)), contain.Disk{})
		if err != nil {
			return false, err
		}
		if permission.InsideGitDir(dirs, edited...) {
			return true, nil
		}
	}
	return false, nil
}

func (t *Tool) inAny(loc execution.FileLocation, dirs []string) (bool, error) {
	realRoot, err := filepath.EvalSymlinks(t.cfg.SessionRoot)
	if err != nil {
		return false, fmt.Errorf("resolving the session root: %w", err)
	}
	resolved := filepath.Join(realRoot, loc.Resolved)
	if _, held := contain.Respelled(resolved, dirs); held {
		return true, nil
	}
	edited := []string{loc.Path, resolved}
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

func within(path, dir string) bool {
	p, d := strings.ToLower(filepath.ToSlash(path)), strings.ToLower(filepath.ToSlash(dir))
	return d == "." || p == d || strings.HasPrefix(p, d+"/")
}
