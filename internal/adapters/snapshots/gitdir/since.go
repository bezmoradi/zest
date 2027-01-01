package gitdir

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

func (r *Repo) ChangedSince(ctx context.Context, from string, names []string) (name string, err error) {
	release, err := r.hold(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	defer func() { err = onlyTooLong(err) }()
	ctx, cancel := withLimit(ctx, domain.SnapshotTimeLimit+timeFor(r.written))
	defer cancel()
	ctx, done := r.stopAtIgnorePipe(ctx)
	defer done()
	g, err := r.open(ctx)
	if err != nil {
		return "", err
	}
	p, err := openProject(r.root, g.foldsCase)
	if err != nil {
		return "", err
	}
	name, err = r.changedSince(ctx, g, p, from, names)
	return name, errors.Join(err, p.close())
}

func (r *Repo) changedSince(ctx context.Context, g *git, p *project, from string, names []string) (string, error) {
	snap, err := r.take(ctx, g, knownFiles)
	if err != nil {
		return "", err
	}
	w := &undoWork{git: g}
	if w.before, err = r.layoutOf(ctx, g, from); err != nil {
		return "", err
	}
	if w.now, err = r.layoutOf(ctx, g, snap.id); err != nil {
		return "", err
	}
	if err := errors.Join(w.before.list(ctx, g), w.now.list(ctx, g)); err != nil {
		return "", err
	}
	w.after = w.before
	changes, err := r.diff(ctx, g, w.before, w.now)
	if err != nil {
		return "", err
	}
	knownBefore := make(map[string]bool, len(w.before.files))
	for name := range w.before.files {
		knownBefore[g.key(name)] = true
	}
	asked := make(map[string]change, len(names))
	for _, name := range names {
		if _, known := w.before.files[name]; known {
			asked[name] = change{}
			continue
		}
		if knownBefore[g.key(name)] || domain.IsFolder(name) || w.before.modes.hid(name) {
			continue
		}
		info, err := p.lstat(name)
		if err != nil {
			return "", err
		}
		if info != nil && !info.IsDir() {
			return name, nil
		}
	}
	if err := w.seeIgnored(ctx, p, asked, changes, changes); err != nil {
		return "", err
	}
	keys := make(map[string]bool, len(changes))
	for name := range changes {
		keys[g.key(name)] = true
	}
	for _, name := range names {
		if keys[g.key(name)] {
			return name, nil
		}
	}
	return "", nil
}
