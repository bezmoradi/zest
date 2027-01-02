package gitdir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

var ErrPlanChanged = domain.UndoErrorf("the files changed since `/undo` showed its plan; run `/undo` again")

const (
	absent      = "000000"
	modeChanged = "mode"
	unread      = "unread"
	closed      = "closed"
)

type change struct {
	oldMode string
	newMode string
	oldID   string
	newID   string
}

func (c change) onlyMode() bool {
	return c.oldMode == modeChanged || c.oldID != "" && c.oldID == c.newID && (c.oldMode == linkEntry) == (c.newMode == linkEntry) && c.newMode != unread
}

func (c change) how() domain.FileChange {
	switch absent {
	case c.oldMode:
		return domain.FileCreated
	case c.newMode:
		return domain.FileDeleted
	}
	return domain.FileChanged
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
		name, c := string(fields[i+1]), change{oldMode: meta[0], newMode: meta[1], oldID: meta[2], newID: meta[3]}
		switch {
		case c.oldMode == absent && from.modes.hid(name):
			appeared[name] = true
		case from.modes.unread(name) || from.modes.closed(name):
		default:
			if to.modes.unread(name) {
				c.newMode = unread
			}
			changes[name] = c
		}
	}
	if err := unknownContents(ctx, g, from, to, changes); err != nil {
		return nil, err
	}
	for _, modes := range []pathModes{from.modes, to.modes} {
		for name := range modes {
			if _, listed := changes[name]; listed || from.modes.of(name) == to.modes.of(name) || from.modes.closed(name) || to.modes.closed(name) || from.modes[name].nested && to.modes[name].nested {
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

func unknownContents(ctx context.Context, g *git, from, to *layout, changes map[string]change) error {
	for name := range from.modes {
		if !from.modes.unread(name) || to.modes.hid(name) {
			continue
		}
		if err := to.list(ctx, g); err != nil {
			return err
		}
		if _, still := to.files[name]; !still && !from.modes.closed(name) {
			changes[name] = change{oldMode: unread, newMode: absent}
		}
	}
	for name, p := range to.modes {
		if !p.unseen || p.nested {
			continue
		}
		if err := from.list(ctx, g); err != nil {
			return err
		}
		if p.shut {
			for file, f := range from.files {
				if _, seenChanged := changes[file]; !seenChanged && strings.HasPrefix(rootFolder+file, rootFolder+strings.TrimPrefix(name, rootFolder)) && !from.modes.unread(file) && !from.modes.closed(file) {
					changes[file] = change{oldMode: f.mode, newMode: closed, oldID: f.id}
				}
			}
			continue
		}
		if domain.IsFolder(name) || from.modes.hid(name) || to.modes.closed(name) {
			continue
		}
		c := change{oldMode: absent, newMode: unread}
		if f, known := from.files[name]; known {
			c.oldMode, c.oldID = f.mode, f.id
		}
		changes[name] = c
	}
	return nil
}

func inBoth(ctx context.Context, g *git, name string, from, to *layout, appeared bool) (bool, error) {
	if !domain.IsFolder(name) {
		unseenBefore, unseenAfter := from.modes[name].unseen, to.modes[name].unseen
		if unseenBefore && !appeared && !unseenAfter {
			if err := to.list(ctx, g); err != nil {
				return false, err
			}
			_, appeared = to.files[name]
		}
		return unseenBefore && (appeared || unseenAfter) || !unseenBefore && !unseenAfter && !appeared, nil
	}
	if err := errors.Join(from.list(ctx, g), to.list(ctx, g)); err != nil {
		return false, err
	}
	return from.has(name) && to.has(name), nil
}

type undoWork struct {
	git          *git
	plan         domain.UndoPlan
	paths        map[string]domain.PathChange
	since        map[string]bool
	listed       map[string]bool
	actual       map[string]string
	made         map[string]bool
	edited       map[string]bool
	closed       map[string]bool
	repositories map[string]bool
	origins      map[stamp]bool
	before       *layout
	after        *layout
	now          *layout
}

func (w *undoWork) key(name string) string {
	if actual, ok := w.actual[name]; ok {
		name = actual
	}
	return w.git.key(name)
}

func (w *undoWork) leaveOut(name string, reason domain.UncoveredReason) {
	w.plan.Uncovered = append(w.plan.Uncovered, domain.Uncovered{Path: name, Reason: reason})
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

func (r *Repo) Plan(ctx context.Context, target domain.Undoable) (plan domain.UndoPlan, err error) {
	release, err := r.hold(ctx)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	defer release()
	defer func() { err = onlyTooLong(err) }()
	ctx, cancel := withLimit(ctx, 3*domain.SnapshotTimeLimit+timeFor(r.written))
	defer cancel()
	ctx, done := r.stopAtIgnorePipe(ctx)
	defer done()
	r.cleared = false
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
	snap, err := r.take(ctx, g, knownFiles)
	wg.Wait()
	if err != nil {
		return nil, err
	}
	w := &undoWork{git: g, plan: domain.UndoPlan{Target: target}, paths: map[string]domain.PathChange{}, since: map[string]bool{}, listed: map[string]bool{}, actual: map[string]string{}, edited: map[string]bool{}, closed: map[string]bool{}, repositories: map[string]bool{}, made: map[string]bool{}}
	for _, l := range []struct {
		id string
		to **layout
	}{{target.Before, &w.before}, {target.After, &w.after}, {snap.id, &w.now}} {
		if *l.to, err = r.layoutOf(ctx, g, l.id); err != nil {
			return nil, err
		}
		if err := (*l.to).list(ctx, g); err != nil {
			return nil, err
		}
	}
	if err := w.now.addNewFolders(ctx, g); err != nil {
		return nil, err
	}
	w.origins = w.before.origins()
	changed, err := r.diff(ctx, g, w.before, w.after)
	if err != nil {
		return nil, err
	}
	drifted, err := r.diff(ctx, g, w.after, w.now)
	if err != nil {
		return nil, err
	}
	different, err := r.diff(ctx, g, w.before, w.now)
	if err != nil {
		return nil, err
	}
	if err := w.seeIgnored(ctx, p, changed, drifted, different); err != nil {
		return nil, err
	}
	for _, file := range target.Edited {
		if name, inside := nameIn(r.root, file); inside {
			w.edited[g.key(name)] = true
		}
	}
	for name := range changed {
		if err := w.sort(p, name, changed, different); err != nil {
			return nil, err
		}
	}
	if err := w.leaveOutOpened(p); err != nil {
		return nil, err
	}
	for name := range drifted {
		if !domain.IsFolder(name) {
			w.since[w.key(name)] = true
		}
	}
	if err := w.judge(p); err != nil {
		return nil, err
	}
	since := map[string]bool{}
	for name := range w.paths {
		since[name] = w.since[w.key(name)]
	}
	uncovered := slices.SortedFunc(slices.Values(w.plan.Uncovered), func(a, b domain.Uncovered) int { return strings.Compare(a.Path, b.Path) })
	w.plan = domain.PlanUndo(target, w.paths, since)
	w.plan.Uncovered, w.plan.Closed = uncovered, slices.Sorted(maps.Keys(w.closed))
	if w.plan.Edited, w.plan.NotCovered, err = r.sortEdits(ctx, g, target, w.paths); err != nil {
		return nil, err
	}
	if w.plan.OnlyModes, err = w.onlyModes(p, different); err != nil {
		return nil, err
	}
	for name := range changed {
		if _, still := different[name]; !still {
			w.plan.AsBefore = true
		}
	}
	w.plan.RepositoryErr, w.plan.RepositoryTook = repositoryErr, repositoryTook
	w.plan.CommitsUnknown = repositoryErr != nil || target.Repository == domain.RepositoryUnknown
	w.plan.RepositoryMoved = !w.plan.CommitsUnknown && repository != target.Repository
	return w, nil
}

func (w *undoWork) onlyModes(p *project, different map[string]change) (map[string]bool, error) {
	only := map[string]bool{}
	for name := range w.paths {
		if c, differs := different[name]; domain.IsFolder(name) || !differs || !c.onlyMode() {
			continue
		}
		info, err := p.lstat(name)
		if err != nil {
			return nil, err
		}
		if info != nil && (w.before.modes.unread(name) || !hasOtherNames(info)) {
			only[name] = true
		}
	}
	return only, nil
}

func (w *undoWork) sort(p *project, name string, changed, different map[string]change) error {
	c := changed[name]
	repository, err := w.repositoryOf(p, name)
	if err != nil {
		return err
	}
	inside := repository != ""
	if inside || c.newMode == closed || c.oldMode == unread {
		reason := domain.InRepository
		switch {
		case inside:
		case c.newMode == closed:
			reason = domain.ClosedByTask
		default:
			reason = domain.ClosedBefore
		}
		tellsNew := w.edited[w.key(name)]
		if inside && !tellsNew {
			if tellsNew, err = w.madeRepository(p, repository); err != nil {
				return err
			}
		}
		still, err := w.stillChanged(p, name, c, tellsNew)
		if err == nil && still && reason == domain.ClosedBefore {
			info, lookErr := p.lstat(name)
			still, err = info == nil, lookErr
		}
		if err == nil && still {
			w.leaveOut(name, reason)
		}
		return err
	}
	if _, differs := different[name]; !differs && !domain.IsFolder(name) && !w.now.modes.closed(name) {
		if above, err := p.replacedAbove(name); err != nil || above == "" {
			return err
		}
	}
	if c.newMode == absent {
		if w.actual[name], err = p.spelled(name, func(name string) bool { return changed[name].oldMode == absent }); err != nil {
			return err
		}
	}
	w.paths[name] = domain.PathChange{WasAbsent: c.oldMode == absent, NowAbsent: c.newMode == absent}
	w.listed[w.key(name)] = true
	w.made[w.key(name)] = w.made[w.key(name)] || c.oldMode == absent
	for folder := range foldersAbove(name) {
		if closedAs := w.after.modes[folder]; closedAs.shut {
			info, err := p.root.Lstat(localPath(folder))
			if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
				return fmt.Errorf("reading the folder %s: %w", folder, cause(err))
			}
			if err != nil || fingerprint(info) != closedAs.print {
				w.since[w.key(name)] = true
			}
		}
	}
	if c.newMode == unread {
		info, err := p.lstat(name)
		if err != nil {
			return err
		}
		if info == nil || fingerprint(info) != w.after.modes[name].print {
			w.since[w.key(name)] = true
		}
	}
	return nil
}

func (w *undoWork) judge(p *project) error {
	var old []string
	for name, c := range w.paths {
		if domain.IsFolder(name) || !c.WasAbsent || !w.older(name) {
			continue
		}
		info, err := p.lstat(name)
		if err != nil {
			return err
		}
		if info != nil {
			old = append(old, name)
		}
	}
	for _, name := range old {
		w.since[w.key(name)] = true
	}
	same, err := w.settle(p)
	if err != nil {
		return err
	}
	for _, name := range old {
		w.leaveOut(name, domain.OlderThanTask)
		delete(w.paths, name)
	}
	for _, name := range same {
		if _, listed := w.paths[name]; listed {
			w.leaveOut(name, domain.SameFile)
			delete(w.paths, name)
		}
	}
	return nil
}

func (w *undoWork) settle(p *project) ([]string, error) {
	if err := w.comparePaths(p); err != nil {
		return nil, err
	}
	same, err := w.keepSameFiles(p)
	if err != nil {
		return nil, err
	}
	return same, w.keepFilledFolders(p)
}

func (w *undoWork) repositoryOf(p *project, name string) (string, error) {
	for folder := range foldersAbove(name) {
		if w.after.modes[folder].nested || w.now.modes[folder].nested {
			return folder, nil
		}
	}
	for folder := range foldersAbove(name) {
		if state, err := p.look(folder); err != nil || state.kind != folderReal {
			return "", err
		}
		if folder != rootFolder {
			if state, err := p.look(folder + gitFolder); err != nil {
				return "", err
			} else if state.kind == folderReal || state.kind == folderReplaced {
				return folder, nil
			}
		} else if !insideAny(gitFolderParts, name) {
			continue
		}
		if is, err := p.isGitFolder(folder); err != nil {
			return "", err
		} else if is {
			return folder, nil
		}
	}
	return "", nil
}

func (w *undoWork) madeRepository(p *project, folder string) (bool, error) {
	if made, known := w.repositories[folder]; known {
		return made, nil
	}
	state, err := p.look(folder + gitFolder)
	if err != nil {
		return false, err
	}
	made := false
	if state.kind == folderReal || state.kind == folderReplaced {
		for name := range w.before.files {
			if _, still := w.after.files[name]; still && strings.HasPrefix(name, folder) {
				made = true
				break
			}
		}
	}
	w.repositories[folder] = made
	return made, nil
}

func (w *undoWork) comparePaths(p *project) error {
	var folders, files []string
	for name := range w.paths {
		if domain.IsFolder(name) {
			folders = append(folders, name)
		} else {
			files = append(files, name)
		}
	}
	emptied, err := w.emptiedFolders(p)
	if err != nil {
		return err
	}
	for _, name := range topFirst(append(folders, emptied...)) {
		if err := w.compareFolder(p, name); err != nil {
			return err
		}
	}
	slices.Sort(files)
	for _, name := range files {
		if err := w.compareFile(p, name); err != nil {
			return err
		}
	}
	return nil
}

func (w *undoWork) emptiedFolders(p *project) ([]string, error) {
	var emptied []string
	for name := range w.before.folders {
		if w.after.has(name) {
			continue
		}
		if repository, err := w.repositoryOf(p, name); err != nil {
			return nil, err
		} else if repository != "" {
			continue
		}
		state, err := p.folder(name)
		if err != nil {
			return nil, err
		}
		if state.kind == folderReal && state.mode != w.before.modes.of(name) {
			w.paths[name] = domain.PathChange{}
			emptied = append(emptied, name)
		}
	}
	return emptied, nil
}

func (w *undoWork) compareFolder(p *project, name string) error {
	state, err := p.folder(name)
	if err != nil {
		return err
	}
	if state.kind == folderReal && state.mode == w.before.modes.of(name) {
		delete(w.paths, name)
		return nil
	}
	shut, err := w.shutAbove(p, name)
	if err != nil {
		return err
	}
	if shut || state.kind != folderHidden && (state.kind != folderReal || !w.asTheTaskLeftIt(name, state.mode)) {
		w.since[w.key(name)] = true
	}
	return nil
}

func (w *undoWork) compareFile(p *project, name string) error {
	above, err := p.replacedAbove(name)
	if err != nil {
		return err
	}
	if above != "" {
		if key := w.key(above); !w.listed[key] || w.since[key] {
			w.since[w.key(name)] = true
		}
		return nil
	}
	shut, err := w.shutAbove(p, name)
	if err != nil {
		return err
	}
	back, err := w.reappeared(p, name)
	if err != nil {
		return err
	}
	if back || shut {
		w.since[w.key(name)] = true
	}
	return nil
}

func (w *undoWork) closedAbove(p *project, name string) (string, error) {
	type realFolder struct {
		name string
		mode fs.FileMode
	}
	var there []realFolder
	missing := false
	for folder := range foldersAbove(name) {
		state, err := p.look(folder)
		if err != nil {
			return "", err
		}
		if state.kind != folderReal {
			missing = state.kind == folderMissing
			break
		}
		there = append(there, realFolder{name: folder, mode: state.mode})
	}
	for i, folder := range there {
		if _, listed := w.paths[folder.name]; listed && !w.since[w.key(folder.name)] || w.asTheTaskLeftIt(folder.name, folder.mode) {
			continue
		}
		need := mayRead | mayEnter
		if i == len(there)-1 && (missing || !domain.IsFolder(name)) {
			need |= mayWrite
		}
		if !allows(p.dir, folder.name, need) {
			return folder.name, nil
		}
	}
	return "", nil
}

func (w *undoWork) shutAbove(p *project, name string) (bool, error) {
	folder, err := w.closedAbove(p, name)
	if folder != "" {
		w.closed[folder] = true
	}
	return folder != "", err
}

func (w *undoWork) reappeared(p *project, name string) (bool, error) {
	if !w.paths[name].NowAbsent || w.made[w.key(name)] {
		return false, nil
	}
	info, err := p.lstat(name)
	if err != nil || info == nil {
		return false, err
	}
	return !info.IsDir(), nil
}

func (w *undoWork) keepFilledFolders(p *project) error {
	var occupied []string
	for name, c := range w.paths {
		if domain.IsFolder(name) || c.WasAbsent || w.since[w.key(name)] {
			continue
		}
		filled, err := p.holds(name, func(inside string) bool {
			change, listed := w.paths[inside]
			return !listed || !change.WasAbsent || w.since[w.key(inside)]
		})
		if err != nil {
			return err
		}
		if filled {
			occupied = append(occupied, name)
		}
	}
	for _, name := range occupied {
		w.since[w.key(name)] = true
	}
	return nil
}

func (w *undoWork) keepSameFiles(p *project) (same []string, err error) {
	kept := map[fileID]bool{}
	for _, since := range []bool{true, false} {
		for name, c := range w.paths {
			if domain.IsFolder(name) || w.since[w.key(name)] != since || !since && (!c.WasAbsent || len(kept) == 0) {
				continue
			}
			info, err := p.lstat(name)
			if err != nil {
				return nil, err
			}
			if info == nil {
				continue
			}
			if id, ok := identify(info); ok && since {
				kept[id] = true
			} else if ok && kept[id] {
				same = append(same, name)
			}
		}
	}
	for _, name := range same {
		w.since[w.key(name)] = true
	}
	return same, nil
}

func (p *project) holds(folder string, stays func(name string) bool) (bool, error) {
	info, err := p.lstat(folder)
	if err != nil || info == nil || !info.IsDir() {
		return false, err
	}
	found := false
	err = fs.WalkDir(p.root.FS(), folder, func(name string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrPermission) || err == nil && !d.IsDir() && stays(name):
			found = true
			return fs.SkipAll
		case err != nil:
			return fmt.Errorf("reading the folder %s: %w", name, cause(err))
		}
		return nil
	})
	return found, err
}

func (p *project) splitOccupied(names []string) (free, occupied []string, err error) {
	var errs []error
	for _, name := range names {
		filled, err := p.holds(name, func(string) bool { return true })
		if filled || err != nil {
			occupied, errs = append(occupied, name), append(errs, err)
			continue
		}
		free = append(free, name)
	}
	return free, occupied, errors.Join(errs...)
}

func notPlanned(err error) error {
	if slow, ok := errors.AsType[*domain.TookTooLongError](err); ok {
		return domain.UndoErrorf("finding out what to undo %s, so Zest stopped; run `/undo` again", slow.Took())
	}
	return err
}

func notChecked(err error) error {
	if slow, ok := errors.AsType[*domain.TookTooLongError](err); ok {
		return domain.UndoErrorf("checking which files went back %s, so Zest stopped; run `/undo` again to check", slow.Took())
	}
	return fmt.Errorf("checking which files went back: %w", err)
}

func (r *Repo) Undo(ctx context.Context, shown domain.UndoPlan, overwrite bool, tell domain.UndoProgress) (domain.UndoRecord, error) {
	asked := ctx
	release, err := r.hold(ctx)
	if err != nil {
		return domain.UndoRecord{}, stoppedOr(asked, err)
	}
	defer release()
	files := len(shown.Restore) + len(shown.Remove) + len(shown.BringBack) + len(shown.Conflicts)
	ctx, cancel := withLimit(ctx, 4*domain.SnapshotTimeLimit+timeFor(2*files+r.written))
	defer cancel()
	ctx, done := r.stopAtIgnorePipe(ctx)
	defer done()
	r.cleared = false
	g, err := r.open(ctx)
	if err != nil {
		return domain.UndoRecord{}, stoppedOr(asked, notPlanned(err))
	}
	p, err := openProject(r.root, g.foldsCase)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	rec, err := r.undo(ctx, g, p, shown, overwrite, tell)
	return rec, errors.Join(stoppedOr(asked, err), p.close())
}

func stoppedOr(asked context.Context, err error) error {
	if err != nil && asked.Err() != nil {
		return domain.ErrUndoStopped
	}
	return err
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

func (r *Repo) undo(ctx context.Context, g *git, p *project, shown domain.UndoPlan, overwrite bool, tell domain.UndoProgress) (domain.UndoRecord, error) {
	w, err := r.plan(ctx, g, p, shown.Target)
	if err != nil {
		return domain.UndoRecord{}, notPlanned(err)
	}
	if !w.plan.Same(shown) {
		return domain.UndoRecord{}, ErrPlanChanged
	}
	s, err := w.steps(p, overwrite)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	slices.Sort(s.restore)
	earlier, number, err := r.keptNumber(g.gitDir, shown.Target.ID)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	kept := newKeptFolder(g.gitDir, number)
	record, err := startUndoing(g.gitDir, p, number, shown.Target.ID, slices.Concat(s.restore, s.remove))
	if err != nil {
		return domain.UndoRecord{}, err
	}
	for _, path := range earlier.finished {
		if err := removeRecord(path); err != nil {
			return domain.UndoRecord{}, errors.Join(err, record.file.Close())
		}
	}
	rec, err := r.apply(ctx, g, p, w, s, newFolderKeeper(p, w, kept, record, s.folders), tell)
	left, endErr := record.end(g.gitDir)
	var keptErr error
	rec.Kept, keptErr = kept.kept()
	rec.KeptEarlier = earlier.unusable
	rec.NotCleared = r.tell(slices.Concat(r.notCleared, left))
	return rec, errors.Join(err, endErr, keptErr)
}

func (r *Repo) apply(ctx context.Context, g *git, p *project, w *undoWork, s undoSteps, keeper *folderKeeper, tell domain.UndoProgress) (domain.UndoRecord, error) {
	rec := domain.UndoRecord{ID: w.plan.Target.ID, Left: s.left, NotCovered: slices.Sorted(slices.Values(slices.Concat(w.plan.NotCovered, w.plan.UncoveredPaths())))}
	openErr := keeper.openFor(s.restore, s.remove)
	progress := &undoProgress{total: len(s.restore) + len(s.remove), tell: tell}
	removed, removeErr := keeper.remove(ctx, s.remove, progress)
	p.forget()
	free, occupied, occupiedErr := p.splitOccupied(s.restore)
	s.restore, rec.Left = free, append(rec.Left, occupied...)
	written, restoreErr := r.restore(ctx, g, keeper, s.restore, progress)
	stopped := context.Cause(ctx)
	if slow, ok := errors.AsType[*domain.TookTooLongError](stopped); ok {
		stopped = domain.UndoErrorf("%w, so Zest stopped; what is back stays back, and the next `/undo` takes back the rest", slow)
	}
	var notBack map[string]change
	var checkErr error
	if stopped == nil {
		notBack, checkErr = r.notBack(ctx, g, p, w, s, written)
	}
	diskErr := keeper.record.handToDisk()
	unsettled, folderErr := keeper.finish()
	folderErrs := []error{folderErr}
	isNotBack := func(name string) bool {
		if stopped != nil {
			return !written[name] && !removed[name]
		}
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
		case state.kind == folderHidden:
			folderErrs = append(folderErrs, p.modeNotBack(name))
			rec.Failed = append(rec.Failed, name)
		case err != nil || state.kind == folderReal && state.mode != w.before.modes.of(name):
			folderErrs = append(folderErrs, err)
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
		checkErr = notChecked(checkErr)
	}
	return rec, errors.Join(stopped, openErr, removeErr, occupiedErr, restoreErr, checkErr, diskErr, fewErrors(folderErrs))
}

func (r *Repo) notBack(ctx context.Context, g *git, p *project, w *undoWork, s undoSteps, written map[string]bool) (map[string]change, error) {
	if err := r.indexRestored(ctx, g, w.before, written); err != nil {
		return nil, err
	}
	snap, err := r.take(ctx, g, knownFiles)
	if err != nil {
		return nil, err
	}
	r.written = 0
	final, err := r.layoutOf(ctx, g, snap.id)
	if err != nil {
		return nil, err
	}
	changes, err := r.diff(ctx, g, w.before, final)
	if err != nil {
		return nil, err
	}
	p.forget()
	var unlisted []string
	for _, name := range s.restore {
		if changes[name].newMode == absent {
			unlisted = append(unlisted, name)
		}
	}
	back, err := w.stillAs(ctx, p, w.before, unlisted)
	if err != nil {
		return nil, err
	}
	for _, name := range back {
		delete(changes, name)
	}
	for _, name := range s.remove {
		if there, err := p.stillThere(name); err != nil {
			return nil, err
		} else if _, listed := changes[name]; there && !listed {
			changes[name] = change{oldMode: absent}
		}
	}
	return changes, nil
}

func (k *folderKeeper) remove(ctx context.Context, names []string, progress *undoProgress) (removed map[string]bool, err error) {
	removed = map[string]bool{}
	folders := k.madeFolders(names)
	if err := k.record.empties(folders); err != nil {
		return removed, err
	}
	var errs []error
	emptied := map[string]bool{}
	for batch := range slices.Chunk(names, batchFiles) {
		if ctx.Err() != nil {
			break
		}
		files, err := k.takeAway(context.WithoutCancel(ctx), batch)
		errs = append(errs, err)
		for _, f := range files {
			if f.err != nil {
				errs = append(errs, fmt.Errorf("removing %s: %w", f.name, k.withAdvice(f.name, f.err)))
				continue
			}
			removed[f.name] = true
			for dir := path.Dir(f.name); dir != "."; dir = path.Dir(dir) {
				emptied[dir] = true
			}
		}
		progress.add(len(batch))
	}
	for _, dir := range folders {
		if !emptied[dir] {
			continue
		}
		entries, err := fs.ReadDir(k.root.FS(), dir)
		if isGone(err) || len(entries) > 0 {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reading the folder %s: %w", dir, cause(err)))
			continue
		}
		if err := k.removeFolder(dir); err != nil && !isGone(err) && !isFilled(err) {
			errs = append(errs, fmt.Errorf("removing the empty folder %s: %w", dir, k.toDeleteByHand(dir, err)))
		}
	}
	return removed, fewErrors(errs)
}

func (k *folderKeeper) madeFolders(names []string) []string {
	made := map[string]bool{}
	for _, name := range names {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if !k.work.before.has(dir + "/") {
				made[dir] = true
			}
		}
	}
	ordered := slices.Sorted(maps.Keys(made))
	slices.Reverse(ordered)
	return ordered
}

func (k *folderKeeper) takeAway(ctx context.Context, names []string) ([]*takenFile, error) {
	files := make([]*takenFile, 0, len(names))
	for _, name := range names {
		files = append(files, k.record.taking(name))
	}
	flushErr := k.setAside(ctx, files)
	err := inParallel(ctx, len(files), func(i int) error {
		t := files[i]
		if !t.copied {
			return nil
		}
		t.err = k.within(t.name, func(dir *os.Root, base string) error {
			if flushErr != nil {
				return errors.Join(flushErr, k.kept.giveBack(k.project, dir, t, base))
			}
			return k.kept.drop(k.project, dir, t)
		})
		return nil
	})
	return files, err
}

func (k *folderKeeper) setAside(ctx context.Context, files []*takenFile) error {
	var there []*takenFile
	for _, t := range files {
		if info, err := k.root.Lstat(localPath(t.name)); err == nil && !info.IsDir() {
			there = append(there, t)
		}
	}
	if err := leftAlone(k.record.takes(there)); err != nil {
		for _, t := range files {
			t.err = err
		}
		return nil
	}
	err := inParallel(ctx, len(files), func(i int) error {
		files[i].err = k.kept.take(k.project, files[i])
		return nil
	})
	return errors.Join(err, k.kept.flush(files))
}
