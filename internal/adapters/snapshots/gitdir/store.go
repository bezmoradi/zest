package gitdir

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

var (
	_ ports.SnapshotStore = (*Store)(nil)
	_ ports.Snapshots     = (*Repo)(nil)
)

var ErrPlanChanged = errors.New("the files changed since /undo showed its plan; run /undo again")

type Store struct {
	dir     string
	env     []string
	own     []string
	findGit func(root string) (string, error)
	left    func(sessionID string, err error)
}

func NewStore(dir string, env, own []string, findGit func(root string) (string, error), left func(sessionID string, err error)) *Store {
	return &Store{dir: dir, env: env, own: own, findGit: findGit, left: left}
}

func (s *Store) For(sessionID, root string) ports.Snapshots {
	return &Repo{store: s.dir, env: s.env, own: s.own, id: sessionID, root: root, findGit: s.findGit, left: s.left}
}

func (s *Store) Remove(sessionID string) error {
	if err := checkSessionID(sessionID); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(s.dir, sessionID)); err != nil {
		return fmt.Errorf("delete the snapshots of session %s: %w", sessionID, err)
	}
	return nil
}

func (s *Store) IDs() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the snapshots folder: %w", err)
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && checkSessionID(e.Name()) == nil {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

func checkSessionID(id string) error {
	if id == "" || filepath.Base(id) != id || strings.HasPrefix(id, ".") {
		return fmt.Errorf("session ID %q can't name a snapshot folder", id)
	}
	return nil
}

type Repo struct {
	store   string
	env     []string
	own     []string
	id      string
	root    string
	findGit func(root string) (string, error)
	left    func(sessionID string, err error)

	mu        sync.Mutex
	off       error
	stored    map[string]bool
	modes     map[string]fileModes
	seen      []indexEntry
	seenModes []seenMode
	seenAt    uint32
	refused   []string
}

func (r *Repo) open(ctx context.Context) (*git, error) {
	if err := checkSessionID(r.id); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(r.store, 0o700); err != nil {
		return nil, fmt.Errorf("creating the snapshots folder: %w", err)
	}
	path, err := r.findGit(r.root)
	if err != nil {
		r.off = err
		return nil, err
	}
	gitDir := filepath.Join(r.store, r.id)
	g := newGit(path, gitDir, r.root, r.env)
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(gitDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("creating the snapshot folder: %w", err)
		}
		if _, err := g.run(ctx, nil, "init", "-q", "--template="); err != nil {
			return nil, err
		}
		r.stored, r.seen, r.seenModes = nil, nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("reading the snapshot folder: %w", err)
	}
	if err := r.writeExclude(gitDir); err != nil {
		return nil, err
	}
	return g, nil
}

func (r *Repo) writeExclude(gitDir string) error {
	roots := []string{filepath.Clean(r.root)}
	if real, err := filepath.EvalSymlinks(r.root); err == nil && real != roots[0] {
		roots = append(roots, real)
	}
	var patterns []byte
	seen := map[string]bool{}
	for _, own := range r.own {
		for _, root := range roots {
			rel, err := filepath.Rel(root, own)
			if err != nil || rel == "." || !filepath.IsLocal(rel) || seen[rel] {
				continue
			}
			seen[rel] = true
			if strings.ContainsAny(rel, "\n\r") {
				r.off = fmt.Errorf("the project holds Zest's own folder %q, whose name has a line break, so git can't leave it out of snapshots; Zest takes no snapshots in this session", own)
				return r.off
			}
			patterns = append(patterns, '/')
			patterns = append(patterns, excludePattern(filepath.ToSlash(rel))...)
			patterns = append(patterns, '\n')
		}
	}
	for _, rel := range r.refused {
		patterns = append(patterns, '/')
		patterns = append(patterns, excludePattern(rel)...)
		patterns = append(patterns, '\n')
	}
	exclude := filepath.Join(gitDir, "info", "exclude")
	if current, err := os.ReadFile(exclude); err == nil && bytes.Equal(current, patterns) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(exclude), 0o700); err != nil {
		return fmt.Errorf("creating the snapshot's exclude folder: %w", err)
	}
	if err := os.WriteFile(exclude, patterns, 0o600); err != nil {
		return fmt.Errorf("writing the list of folders the snapshots leave out: %w", err)
	}
	return nil
}

func excludePattern(rel string) []byte {
	out := make([]byte, 0, len(rel))
	for i := range len(rel) {
		if strings.IndexByte("\\*?[]!# ", rel[i]) >= 0 {
			out = append(out, '\\')
		}
		out = append(out, rel[i])
	}
	return out
}

func (r *Repo) Take(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.off != nil {
		return "", r.off
	}
	g, err := r.open(ctx)
	if err != nil {
		return "", err
	}
	index := filepath.Join(g.gitDir, "index")
	if _, err := os.Stat(index); errors.Is(err, fs.ErrNotExist) {
		return r.first(ctx, g)
	} else if err != nil {
		return "", fmt.Errorf("reading the snapshot index: %w", err)
	} else if idx, err := readIndex(index); err != nil {
		return "", err
	} else if err := r.checkIndexed(idx); err != nil {
		return "", err
	}
	limited, cancel := context.WithTimeout(ctx, takeTimeout)
	defer cancel()
	id, idx, err := r.take(limited, g)
	if err != nil {
		if left, ok := errors.AsType[*leftError](err); ok {
			r.left(r.id, left)
		}
		return "", r.stopOnTimeout(ctx, limited, g, err)
	}
	if err := r.checkIndexed(idx); err != nil {
		return "", err
	}
	return id, nil
}

func (r *Repo) first(ctx context.Context, g *git) (string, error) {
	if err := r.checkSize(ctx, g); err != nil {
		return "", r.dropStopped(ctx, g, err)
	}
	id, idx, err := r.take(ctx, g)
	if err != nil {
		return "", r.dropStopped(ctx, g, err)
	}
	if err := r.checkIndexed(idx); err != nil {
		return "", err
	}
	return id, nil
}

func (r *Repo) dropStopped(ctx context.Context, g *git, err error) error {
	if ctx.Err() == nil {
		return err
	}
	r.stored, r.seen, r.seenModes = nil, nil, nil
	if rmErr := os.RemoveAll(g.gitDir); rmErr != nil {
		rmErr = fmt.Errorf("the session's first snapshot was stopped before it finished, and deleting what it had copied failed: %w", rmErr)
		r.left(r.id, rmErr)
		return rmErr
	}
	return err
}

func (r *Repo) checkIndexed(idx snapshotIndex) error {
	if idx.size > sizeLimit {
		r.off = tooBig()
		return r.off
	}
	return nil
}

func tooBig() error {
	return fmt.Errorf("the project's files that git doesn't ignore are over %d MB, so Zest takes no snapshots in this session", sizeLimit>>20)
}

func (r *Repo) stopOnTimeout(ctx, limited context.Context, g *git, err error) error {
	if ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
		if sizeErr := r.checkSize(ctx, g); sizeErr != nil {
			return sizeErr
		}
		r.off = fmt.Errorf("a snapshot took longer than %s, so Zest takes no more snapshots in this session", takeTimeout)
		return r.off
	}
	return err
}

func (r *Repo) checkSize(ctx context.Context, g *git) (err error) {
	out, err := g.run(ctx, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return fmt.Errorf("opening the project folder: %w", err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the project folder: %w", cerr))
		}
	}()
	var total int64
	for name := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		if len(name) == 0 {
			continue
		}
		info, err := root.Lstat(filepath.FromSlash(string(name)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("measuring the project's files: %w", err)
		}
		if total += info.Size(); total > sizeLimit {
			r.off = tooBig()
			return r.off
		}
	}
	return nil
}

func (r *Repo) take(ctx context.Context, g *git) (id string, idx snapshotIndex, err error) {
	defer func() {
		if err == nil || ctx.Err() == nil {
			return
		}
		if leftErr := errors.Join(removeLock(g.gitDir), removePartialPacks(g.gitDir)); leftErr != nil {
			err = errors.Join(err, &leftError{leftErr})
		}
	}()
	index := filepath.Join(g.gitDir, "index")
	if err := r.addAll(ctx, g); err != nil {
		return "", snapshotIndex{}, err
	}
	idx, err = readIndex(index)
	if errors.Is(err, fs.ErrNotExist) {
		idx, err = snapshotIndex{}, nil
	}
	if err != nil {
		return "", snapshotIndex{}, err
	}
	if r.stored == nil {
		r.stored = map[string]bool{}
	}
	w := treeWriter{objects: filepath.Join(g.gitDir, "objects"), stored: r.stored}
	id, err = w.write(idx.entries)
	if err != nil {
		return "", snapshotIndex{}, err
	}
	blob, err := r.storeModes(ctx, &w, index, idx.entries)
	if err != nil {
		return "", snapshotIndex{}, err
	}
	if blob != "" {
		id += modesSeparator + blob
	}
	return id, idx, nil
}

func (r *Repo) storeModes(ctx context.Context, w *treeWriter, index string, entries []indexEntry) (string, error) {
	modes, err := r.readModes(ctx, index, entries)
	if err != nil || len(modes) == 0 {
		return "", err
	}
	sum, err := w.store("blob", encodeModes(modes))
	if err != nil {
		return "", err
	}
	blob := hex.EncodeToString(sum)
	r.remember(blob, modes)
	return blob, nil
}

func (r *Repo) addAll(ctx context.Context, g *git) error {
	for {
		err := ignoreUnreadable(g.run(ctx, nil, "-c", packEveryFile, "add", "-A", "--ignore-errors", "--", "."))
		ge, ok := errors.AsType[*gitError](err)
		if !ok {
			return err
		}
		fresh := false
		for _, rel := range ge.refusedPaths() {
			if !slices.Contains(r.refused, rel) {
				r.refused = append(r.refused, rel)
				fresh = true
			}
		}
		if !fresh {
			return err
		}
		if err := r.writeExclude(g.gitDir); err != nil {
			return err
		}
	}
}

func ignoreUnreadable(_ []byte, err error) error {
	if ge, ok := errors.AsType[*gitError](err); ok && ge.onlyUnreadable() {
		return nil
	}
	return err
}

type change struct {
	oldMode string
	newMode string
}

func (r *Repo) diff(ctx context.Context, g *git, from, to string) (map[string]change, error) {
	fromTree, err := treeOf(from)
	if err != nil {
		return nil, err
	}
	toTree, err := treeOf(to)
	if err != nil {
		return nil, err
	}
	out, err := g.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--raw", fromTree, toTree)
	if err != nil {
		return nil, err
	}
	fields := bytes.Split(out, []byte{0})
	changes := map[string]change{}
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(string(fields[i]), ":"))
		if len(meta) < 5 {
			return nil, fmt.Errorf("git diff-tree printed a line Zest can't read: %q", fields[i])
		}
		changes[string(fields[i+1])] = change{oldMode: meta[0], newMode: meta[1]}
	}
	fromModes, err := r.modesOf(ctx, g, from)
	if err != nil {
		return nil, err
	}
	toModes, err := r.modesOf(ctx, g, to)
	if err != nil {
		return nil, err
	}
	for _, names := range []fileModes{fromModes, toModes} {
		for name := range names {
			if _, seen := changes[name]; seen || fromModes.of(name) == toModes.of(name) {
				continue
			}
			changes[name] = change{oldMode: modeChanged, newMode: modeChanged}
		}
	}
	return changes, nil
}

const (
	absent      = "000000"
	modeChanged = "mode"
)

const (
	packEveryFile       = "core.bigFileThreshold=1"
	sizeLimit     int64 = 200 << 20
)

func (r *Repo) Plan(ctx context.Context, target domain.Undoable) (domain.UndoPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*takeTimeout)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	p, _, err := r.plan(ctx, g, target)
	return p, err
}

func (r *Repo) Changed(ctx context.Context, from, to string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, takeTimeout)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return nil, err
	}
	changes, err := r.diff(ctx, g, from, to)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(changes)), nil
}

func (r *Repo) LeftOut() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.refused)
}

func (r *Repo) Diff(ctx context.Context, from, to, path string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, takeTimeout)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return "", err
	}
	fromTree, err := treeOf(from)
	if err != nil {
		return "", err
	}
	toTree, err := treeOf(to)
	if err != nil {
		return "", err
	}
	args := []string{"diff-tree", "-r", "-p", "--no-renames", "--no-color", "--no-ext-diff", "--no-textconv", fromTree, toTree}
	if path != "" {
		args = append(args, "--", path)
	}
	out, err := g.run(ctx, nil, args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (r *Repo) plan(ctx context.Context, g *git, target domain.Undoable) (domain.UndoPlan, map[string]domain.PathChange, error) {
	now, _, err := r.take(ctx, g)
	if err != nil {
		return domain.UndoPlan{}, nil, err
	}
	changed, err := r.diff(ctx, g, target.Before, target.After)
	if err != nil {
		return domain.UndoPlan{}, nil, err
	}
	drifted, err := r.diff(ctx, g, target.After, now)
	if err != nil {
		return domain.UndoPlan{}, nil, err
	}
	paths := make(map[string]domain.PathChange, len(changed))
	for name, c := range changed {
		paths[name] = domain.PathChange{WasAbsent: c.oldMode == absent, NowAbsent: c.newMode == absent}
	}
	since := make(map[string]bool, len(drifted))
	for name := range drifted {
		since[name] = true
	}
	return domain.PlanUndo(target, paths, since), paths, nil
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
	p, changed, err := r.plan(ctx, g, shown.Target)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	if !p.Same(shown) {
		return domain.UndoRecord{}, ErrPlanChanged
	}
	before, err := treeOf(p.Target.Before)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	modes, err := r.modesOf(ctx, g, p.Target.Before)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	restore, remove, left := p.Steps(overwrite, changed)
	removed, applyErr := r.remove(ctx, g, before, remove)
	if len(restore) > 0 {
		list := []byte(strings.Join(restore, "\x00") + "\x00")
		if _, err := g.run(ctx, list, "restore", "--source="+before, "--worktree", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			applyErr = errors.Join(applyErr, err)
		}
		applyErr = errors.Join(applyErr, r.putModesBack(restore, modes))
	}
	notBack, checkErr := r.notBack(ctx, g, p.Target.Before)
	rec := domain.UndoRecord{ID: p.Target.ID, Left: left}
	for _, name := range restore {
		switch {
		case checkErr != nil:
			rec.Unchecked = append(rec.Unchecked, name)
		case notBack[name]:
			rec.Failed = append(rec.Failed, name)
		case slices.Contains(p.BringBack, name):
			rec.BroughtBack = append(rec.BroughtBack, name)
		default:
			rec.Restored = append(rec.Restored, name)
		}
	}
	for _, name := range remove {
		switch {
		case checkErr != nil && removed[name]:
			rec.Unchecked = append(rec.Unchecked, name)
		case checkErr != nil || notBack[name]:
			rec.Failed = append(rec.Failed, name)
		default:
			rec.Removed = append(rec.Removed, name)
		}
	}
	slices.Sort(rec.Restored)
	slices.Sort(rec.Removed)
	slices.Sort(rec.BroughtBack)
	slices.Sort(rec.Failed)
	slices.Sort(rec.Unchecked)
	if checkErr != nil {
		checkErr = fmt.Errorf("checking which files went back: %w", checkErr)
	}
	return rec, errors.Join(applyErr, checkErr)
}

func (r *Repo) notBack(ctx context.Context, g *git, before string) (map[string]bool, error) {
	final, _, err := r.take(ctx, g)
	if err != nil {
		return nil, err
	}
	still, err := r.diff(ctx, g, before, final)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(still))
	for name := range still {
		out[name] = true
	}
	return out, nil
}

func (r *Repo) remove(ctx context.Context, g *git, before string, names []string) (removed map[string]bool, err error) {
	removed = map[string]bool{}
	if len(names) == 0 {
		return removed, nil
	}
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return removed, fmt.Errorf("opening the project folder: %w", err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the project folder: %w", cerr))
		}
	}()
	var errs []error
	dirs := map[string]bool{}
	for _, name := range names {
		if err := root.Remove(filepath.FromSlash(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing %s: %w", name, err))
			continue
		}
		removed[name] = true
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	if len(dirs) == 0 {
		return removed, errors.Join(errs...)
	}
	kept, err := folders(ctx, g, before)
	if err != nil {
		return removed, errors.Join(append(errs, fmt.Errorf("listing the folders before the task, so no empty folder was removed: %w", err))...)
	}
	ordered := slices.Sorted(maps.Keys(dirs))
	slices.Reverse(ordered)
	for _, dir := range ordered {
		if kept[dir] {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), dir)
		if errors.Is(err, fs.ErrNotExist) || len(entries) > 0 {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reading the folder %s: %w", dir, err))
			continue
		}
		if err := root.Remove(filepath.FromSlash(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing the empty folder %s: %w", dir, err))
		}
	}
	return removed, errors.Join(errs...)
}

func folders(ctx context.Context, g *git, tree string) (map[string]bool, error) {
	out, err := g.run(ctx, nil, "ls-tree", "-r", "-d", "-z", "--name-only", tree)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for name := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		if len(name) > 0 {
			names[string(name)] = true
		}
	}
	return names, nil
}

type leftError struct{ err error }

func (e *leftError) Error() string { return e.err.Error() }

func (e *leftError) Unwrap() error { return e.err }

func removeLock(gitDir string) error {
	if err := os.Remove(filepath.Join(gitDir, "index.lock")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the lock git left when it was stopped: %w", err)
	}
	return nil
}

func removePartialPacks(gitDir string) error {
	packs, err := filepath.Glob(filepath.Join(gitDir, "objects", "pack", "tmp_*"))
	if err != nil {
		return fmt.Errorf("listing the pack git left when it was stopped: %w", err)
	}
	var errs []error
	for _, p := range packs {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing the pack git left when it was stopped: %w", err))
		}
	}
	return errors.Join(errs...)
}
