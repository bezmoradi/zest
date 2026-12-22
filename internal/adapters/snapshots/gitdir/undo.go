package gitdir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

var ErrPlanChanged = errors.New("the files changed since /undo showed its plan; run /undo again")

const (
	absent      = "000000"
	modeChanged = "mode"
)

type change struct {
	oldMode string
	newMode string
	oldID   string
}

func (r *Repo) diff(ctx context.Context, g *git, from, to *layout) (map[string]change, error) {
	out, err := g.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--raw", from.tree, to.tree)
	if err != nil {
		return nil, err
	}
	fields := bytes.Split(out, []byte{0})
	changes := map[string]change{}
	appeared := map[string]bool{}
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(string(fields[i]), ":"))
		if len(meta) < 5 {
			return nil, fmt.Errorf("git diff-tree printed a line Zest can't read: %q", fields[i])
		}
		name, c := string(fields[i+1]), change{oldMode: meta[0], newMode: meta[1], oldID: meta[2]}
		if c.oldMode == absent && from.modes.hid(name) {
			appeared[name] = true
			continue
		}
		changes[name] = c
	}
	for _, modes := range []pathModes{from.modes, to.modes} {
		for name := range modes {
			if _, listed := changes[name]; listed || from.modes.of(name) == to.modes.of(name) {
				continue
			}
			comparable, err := inBoth(ctx, g, name, from, to, appeared[name])
			if err != nil {
				return nil, err
			}
			if comparable {
				changes[name] = change{oldMode: modeChanged, newMode: modeChanged}
			}
		}
	}
	return changes, nil
}

func inBoth(ctx context.Context, g *git, name string, from, to *layout, appeared bool) (bool, error) {
	if !domain.IsFolder(name) {
		unseenBefore, unseenAfter := from.modes[name].unseen, to.modes[name].unseen
		return unseenBefore && (appeared || unseenAfter) || !unseenBefore && !unseenAfter && !appeared, nil
	}
	if err := errors.Join(from.listFolders(ctx, g), to.listFolders(ctx, g)); err != nil {
		return false, err
	}
	return from.has(name) && to.has(name), nil
}

type undoWork struct {
	git    *git
	plan   domain.UndoPlan
	paths  map[string]domain.PathChange
	since  map[string]bool
	listed map[string]bool
	actual map[string]string
	edited map[string]bool
	made   map[string]bool
	before *layout
	after  *layout
	now    *layout
}

func (w *undoWork) key(name string) string {
	if actual, ok := w.actual[name]; ok {
		name = actual
	}
	return w.git.key(name)
}

func (w *undoWork) asTheTaskLeftIt(folder string, mode fs.FileMode) bool {
	if w.after.has(folder) {
		return w.after.modes.of(folder) == mode
	}
	return !w.now.has(folder)
}

func (w *undoWork) unlistedReplacement(p *project, name string) (bool, error) {
	above, err := p.replacedAbove(name)
	if err != nil || above == "" {
		return false, err
	}
	return !w.listed[w.key(above)], nil
}

func (r *Repo) Plan(ctx context.Context, target domain.Undoable) (domain.UndoPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*takeTimeout)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	p, err := openProject(r.root, g.foldsCase)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	w, err := r.plan(ctx, g, p, target)
	if err := errors.Join(err, p.close()); err != nil {
		return domain.UndoPlan{}, err
	}
	return w.plan, nil
}

func (r *Repo) plan(ctx context.Context, g *git, p *project, target domain.Undoable) (*undoWork, error) {
	var repository string
	var repositoryErr error
	var repositoryTook time.Duration
	var wg sync.WaitGroup
	wg.Go(func() {
		started := time.Now()
		repository, repositoryErr = r.Repository(ctx)
		repositoryTook = time.Since(started)
	})
	snap, err := r.take(ctx, g)
	wg.Wait()
	if err != nil {
		return nil, err
	}
	w := &undoWork{git: g, paths: map[string]domain.PathChange{}, since: map[string]bool{}, listed: map[string]bool{}, actual: map[string]string{}, edited: map[string]bool{}, made: map[string]bool{}}
	for _, l := range []struct {
		id string
		to **layout
	}{{target.Before, &w.before}, {target.After, &w.after}, {snap.id, &w.now}} {
		if *l.to, err = r.layoutOf(ctx, g, l.id); err != nil {
			return nil, err
		}
		if err := (*l.to).listFolders(ctx, g); err != nil {
			return nil, err
		}
	}
	changed, err := r.diff(ctx, g, w.before, w.after)
	if err != nil {
		return nil, err
	}
	drifted, err := r.diff(ctx, g, w.after, w.now)
	if err != nil {
		return nil, err
	}
	for _, file := range target.Edited {
		if name, inside := nameIn(r.root, file); inside {
			w.edited[g.key(name)] = true
		}
	}
	for name, c := range changed {
		inside, err := w.inRepository(p, name)
		if err != nil {
			return nil, err
		}
		if inside {
			if changed, err := w.stillChanged(p, name, c); err != nil {
				return nil, err
			} else if changed {
				w.plan.InRepository = append(w.plan.InRepository, name)
			}
			continue
		}
		if c.newMode == absent {
			if w.actual[name], err = p.spelled(name); err != nil {
				return nil, err
			}
		}
		w.paths[name] = domain.PathChange{WasAbsent: c.oldMode == absent, NowAbsent: c.newMode == absent}
		w.listed[w.key(name)] = true
		w.made[w.key(name)] = w.made[w.key(name)] || c.oldMode == absent
	}
	for name := range drifted {
		if !domain.IsFolder(name) && !snap.hidden[name] {
			w.since[w.key(name)] = true
		}
	}
	if err := errors.Join(w.compareFolders(p), w.keepSameFiles(p)); err != nil {
		return nil, err
	}
	since := map[string]bool{}
	for name := range w.paths {
		since[name] = w.since[w.key(name)]
	}
	inRepository := slices.Sorted(slices.Values(w.plan.InRepository))
	w.plan = domain.PlanUndo(target, w.paths, since)
	w.plan.InRepository = inRepository
	if w.plan.Edited, w.plan.NotCovered, err = r.sortEdits(ctx, g, target, w.paths); err != nil {
		return nil, err
	}
	w.plan.RepositoryErr, w.plan.RepositoryTook = repositoryErr, repositoryTook
	w.plan.CommitsUnknown = repositoryErr != nil || target.Repository == domain.RepositoryUnknown
	w.plan.RepositoryMoved = !w.plan.CommitsUnknown && repository != target.Repository
	return w, nil
}

func (w *undoWork) inRepository(p *project, name string) (bool, error) {
	if w.after.modes.inNested(name) || w.now.modes.inNested(name) {
		return true, nil
	}
	for folder := range foldersAbove(name) {
		if state, err := p.look(folder); err != nil || state.kind != folderReal {
			return false, err
		}
		if folder != rootFolder {
			if state, err := p.look(folder + gitFolder); err != nil {
				return false, err
			} else if state.kind == folderReal || state.kind == folderReplaced {
				return true, nil
			}
		} else if !insideAny(gitFolderParts, name) {
			continue
		}
		if is, err := p.isGitFolder(folder); err != nil || is {
			return is, err
		}
	}
	return false, nil
}

func (w *undoWork) compareFolders(p *project) error {
	for name := range w.paths {
		if domain.IsFolder(name) {
			state, err := p.folder(name)
			if err != nil {
				return err
			}
			if state.kind != folderHidden && (state.kind != folderReal || state.mode != w.after.modes.of(name)) {
				w.since[w.key(name)] = true
			}
			continue
		}
		above, err := p.replacedAbove(name)
		if err != nil {
			return err
		}
		if above != "" {
			if key := w.key(above); !w.listed[key] || w.since[key] {
				w.since[w.key(name)] = true
			}
			continue
		}
		if back, err := w.reappeared(p, name); err != nil {
			return err
		} else if back {
			w.since[w.key(name)] = true
		}
	}
	for name := range w.before.folders {
		if w.after.has(name) {
			continue
		}
		if inside, err := w.inRepository(p, name); err != nil {
			return err
		} else if inside {
			continue
		}
		state, err := p.folder(name)
		if err != nil {
			return err
		}
		if state.kind == folderReal && state.mode != w.before.modes.of(name) {
			w.paths[name] = domain.PathChange{}
			w.since[w.key(name)] = w.now.has(name)
		}
	}
	return nil
}

func (w *undoWork) reappeared(p *project, name string) (bool, error) {
	if !w.paths[name].NowAbsent || w.made[w.key(name)] {
		return false, nil
	}
	info, err := p.lstat(name)
	if err != nil || info == nil {
		return false, err
	}
	if !info.IsDir() {
		return true, nil
	}
	filled, err := p.isFilledFolder(name)
	return filled && !w.after.has(name+"/"), err
}

func (w *undoWork) keepSameFiles(p *project) error {
	kept := map[fileID]bool{}
	for _, since := range []bool{true, false} {
		for name, c := range w.paths {
			if domain.IsFolder(name) || w.since[w.key(name)] != since || !since && (!c.WasAbsent || len(kept) == 0) {
				continue
			}
			info, err := p.lstat(name)
			if err != nil {
				return err
			}
			if info == nil {
				continue
			}
			if id, ok := identify(info); ok && since {
				kept[id] = true
			} else if ok && kept[id] {
				w.since[w.key(name)] = true
			}
		}
	}
	return nil
}

func (p *project) splitOccupied(names []string) (free, occupied []string, err error) {
	var errs []error
	for _, name := range names {
		filled, err := p.isFilledFolder(name)
		if filled || err != nil {
			occupied, errs = append(occupied, name), append(errs, err)
			continue
		}
		free = append(free, name)
	}
	return free, occupied, errors.Join(errs...)
}

func (p *project) isFilledFolder(name string) (bool, error) {
	info, err := p.lstat(name)
	if err != nil || info == nil || !info.IsDir() {
		return false, err
	}
	inside, err := p.entries(name)
	return len(inside) > 0, err
}

func (r *Repo) Undo(ctx context.Context, shown domain.UndoPlan, overwrite bool) (domain.UndoRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 4*takeTimeout)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	p, err := openProject(r.root, g.foldsCase)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	rec, err := r.undo(ctx, g, p, shown, overwrite)
	return rec, errors.Join(err, p.close())
}

type undoSteps struct {
	restore []string
	remove  []string
	folders []string
	left    []string
}

func (w *undoWork) steps(p *project, overwrite bool) (undoSteps, error) {
	restore, remove, left := w.plan.Steps(overwrite, w.paths)
	s := undoSteps{left: slices.Clone(left)}
	for _, list := range []struct {
		names []string
		files *[]string
	}{{restore, &s.restore}, {remove, &s.remove}} {
		for _, name := range list.names {
			replaced, err := w.unlistedReplacement(p, name)
			switch {
			case err != nil:
				return undoSteps{}, err
			case replaced:
				s.left = append(s.left, name)
			case domain.IsFolder(name):
				s.folders = append(s.folders, name)
			default:
				*list.files = append(*list.files, name)
			}
		}
	}
	return s, nil
}

func (r *Repo) undo(ctx context.Context, g *git, p *project, shown domain.UndoPlan, overwrite bool) (domain.UndoRecord, error) {
	w, err := r.plan(ctx, g, p, shown.Target)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	if !w.plan.Same(shown) {
		return domain.UndoRecord{}, ErrPlanChanged
	}
	s, err := w.steps(p, overwrite)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	rec := domain.UndoRecord{ID: shown.Target.ID, Left: s.left, NotCovered: slices.Sorted(slices.Values(slices.Concat(w.plan.NotCovered, w.plan.InRepository)))}
	keeper := newFolderKeeper(p, w, s.folders)
	openErr := keeper.openFor(s.restore, s.remove)
	removed, removeErr := p.remove(s.remove, w.before)
	p.forget()
	free, occupied, occupiedErr := p.splitOccupied(s.restore)
	s.restore, rec.Left = free, append(rec.Left, occupied...)
	restoreErr := r.restore(ctx, g, keeper, s.restore)
	notBack, checkErr := r.notBack(ctx, g, w.before)
	unsettled, folderErr := keeper.finish()
	isNotBack := func(name string) bool {
		_, still := notBack[name]
		return still
	}
	bringsBack := map[string]bool{}
	for _, name := range w.plan.BringBack {
		bringsBack[name] = true
	}
	for _, name := range s.restore {
		switch {
		case checkErr != nil:
			rec.Unchecked = append(rec.Unchecked, name)
		case isNotBack(name):
			rec.Failed = append(rec.Failed, name)
		case bringsBack[name]:
			rec.BroughtBack = append(rec.BroughtBack, name)
		default:
			rec.Restored = append(rec.Restored, name)
		}
	}
	for _, name := range s.remove {
		switch {
		case checkErr != nil && removed[name]:
			rec.Unchecked = append(rec.Unchecked, name)
		case checkErr != nil || isNotBack(name):
			rec.Failed = append(rec.Failed, name)
		default:
			rec.Removed = append(rec.Removed, name)
		}
	}
	rec.Failed = append(rec.Failed, unsettled...)
	for _, name := range s.folders {
		state, err := p.folder(name)
		switch {
		case slices.Contains(unsettled, name):
		case err != nil || state.kind == folderHidden || state.kind == folderReal && state.mode != w.before.modes.of(name):
			folderErr = errors.Join(folderErr, err)
			rec.Failed = append(rec.Failed, name)
		case state.kind != folderReal:
			rec.Left = append(rec.Left, name)
		default:
			rec.Restored = append(rec.Restored, name)
		}
	}
	for _, names := range [][]string{rec.Restored, rec.Removed, rec.BroughtBack, rec.Left, rec.Failed, rec.Unchecked} {
		slices.Sort(names)
	}
	if checkErr != nil {
		checkErr = fmt.Errorf("checking which files went back: %w", checkErr)
	}
	return rec, errors.Join(openErr, removeErr, occupiedErr, restoreErr, checkErr, folderErr)
}

func (r *Repo) restore(ctx context.Context, g *git, k *folderKeeper, names []string) error {
	if len(names) == 0 {
		return nil
	}
	k.forget()
	errs := []error{k.respell(names), k.makeMissing(names)}
	var stored []byte
	for _, name := range names {
		if !k.work.before.modes[name].unseen {
			stored = append(append(stored, name...), 0)
		}
	}
	if len(stored) > 0 {
		_, err := g.run(ctx, stored, "restore", "--source="+k.work.before.tree, "--worktree", "--pathspec-from-file=-", "--pathspec-file-nul")
		errs = append(errs, err)
	}
	k.forget()
	return errors.Join(append(errs, k.putFileModesBack(names, k.work.before.modes))...)
}

func (r *Repo) notBack(ctx context.Context, g *git, before *layout) (map[string]change, error) {
	snap, err := r.take(ctx, g)
	if err != nil {
		return nil, err
	}
	final, err := r.layoutOf(ctx, g, snap.id)
	if err != nil {
		return nil, err
	}
	return r.diff(ctx, g, before, final)
}

func (p *project) remove(names []string, before *layout) (removed map[string]bool, err error) {
	removed = map[string]bool{}
	var errs []error
	dirs := map[string]bool{}
	for _, name := range names {
		if err := p.root.Remove(localPath(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing %s: %w", name, err))
			continue
		}
		removed[name] = true
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	ordered := slices.Sorted(maps.Keys(dirs))
	slices.Reverse(ordered)
	for _, dir := range ordered {
		if before.has(dir + "/") {
			continue
		}
		entries, err := fs.ReadDir(p.root.FS(), dir)
		if errors.Is(err, fs.ErrNotExist) || len(entries) > 0 {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reading the folder %s: %w", dir, err))
			continue
		}
		if err := p.root.Remove(filepath.FromSlash(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing the empty folder %s: %w", dir, err))
		}
	}
	return removed, errors.Join(errs...)
}
