package gitdir

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

func (r *Repo) sortEdits(ctx context.Context, g *git, target domain.Undoable, changed map[string]domain.PathChange) (map[string]bool, []string, error) {
	byKey := map[string][]string{}
	for name := range changed {
		byKey[g.key(name)] = append(byKey[g.key(name)], name)
	}
	edited := map[string]bool{}
	notCovered := map[string]string{}
	for _, file := range target.Edited {
		name, inside := nameIn(r.root, file)
		if !inside {
			name = file
		}
		if names := byKey[g.key(name)]; inside && len(names) > 0 {
			for _, name := range names {
				edited[name] = true
			}
			continue
		}
		notCovered[name] = file
	}
	if len(notCovered) == 0 {
		return edited, nil, nil
	}
	before, err := treeOf(target.Before)
	if err != nil {
		return nil, nil, err
	}
	after, err := treeOf(target.After)
	if err != nil {
		return nil, nil, err
	}
	covered, err := g.filesOf(ctx, before, after)
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for name, file := range notCovered {
		if covered[g.key(name)] {
			continue
		}
		if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return edited, names, nil
}

func (r *Repo) NotCovered(ctx context.Context, target domain.Undoable) (names []string, err error) {
	release, err := r.hold(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	defer func() { err = onlyTooLong(err) }()
	ctx, cancel := withLimit(ctx, domain.SnapshotTimeLimit)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return nil, err
	}
	_, names, err = r.sortEdits(ctx, g, target, nil)
	return names, err
}

func nameIn(root, file string) (string, bool) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(real, resolved(file))
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func resolved(file string) string {
	dir, rest := filepath.Dir(file), filepath.Base(file)
	for {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return file
		}
		dir, rest = parent, filepath.Join(filepath.Base(dir), rest)
	}
}

func (g *git) key(name string) string {
	if g.foldsCase {
		return folded(name)
	}
	return name
}

func (g *git) filesOf(ctx context.Context, trees ...string) (map[string]bool, error) {
	files := map[string]bool{}
	for _, tree := range trees {
		out, err := g.run(ctx, nil, "ls-tree", "-r", "-z", "--name-only", tree)
		if err != nil {
			return nil, err
		}
		for name := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
			files[g.key(string(name))] = true
		}
	}
	return files, nil
}
