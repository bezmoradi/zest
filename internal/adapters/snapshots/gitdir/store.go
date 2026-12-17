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
	dir string
}

func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) For(sessionID, root string) ports.Snapshots {
	return &Repo{store: s.dir, id: sessionID, root: root}
}

type Repo struct {
	store string
	id    string
	root  string

	mu      sync.Mutex
	off     error
	stored  map[string]bool
	folders int
}

func (r *Repo) open(ctx context.Context) (*git, error) {
	if r.id == "" || filepath.Base(r.id) != r.id || strings.HasPrefix(r.id, ".") {
		return nil, fmt.Errorf("session ID %q can't name a snapshot folder", r.id)
	}
	if err := os.MkdirAll(r.store, 0o700); err != nil {
		return nil, fmt.Errorf("creating the snapshots folder: %w", err)
	}
	gitDir := filepath.Join(r.store, r.id)
	g, err := newGit(gitDir, r.root)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(gitDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("creating the snapshot folder: %w", err)
		}
		if _, err := g.run(ctx, nil, "init", "-q"); err != nil {
			return nil, err
		}
		r.stored = nil
		if err := r.seed(gitDir); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("reading the snapshot folder: %w", err)
	}
	return g, nil
}

func (r *Repo) Take(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.off != nil {
		return "", r.off
	}
	limited, cancel := context.WithTimeout(ctx, takeTimeout)
	defer cancel()
	g, err := r.open(limited)
	if err != nil {
		return "", err
	}
	index := filepath.Join(g.gitDir, "index")
	if _, err := os.Stat(index); errors.Is(err, fs.ErrNotExist) {
		if err := r.checkSize(limited, g); err != nil {
			return "", r.stopOnTimeout(ctx, limited, err)
		}
	} else if err != nil {
		return "", fmt.Errorf("reading the snapshot index: %w", err)
	} else if idx, err := readIndex(index); err != nil {
		return "", err
	} else if err := r.checkIndexed(idx); err != nil {
		return "", err
	}
	id, idx, err := r.take(limited, g)
	if err != nil {
		return "", r.stopOnTimeout(ctx, limited, err)
	}
	if err := r.checkIndexed(idx); err != nil {
		return "", err
	}
	return id, nil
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

func (r *Repo) stopOnTimeout(ctx, limited context.Context, err error) error {
	if ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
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
		if rmErr := os.Remove(filepath.Join(g.gitDir, "index.lock")); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing the lock git left when it was stopped: %w", rmErr))
		}
	}()
	index := filepath.Join(g.gitDir, "index")
	if err := r.stage(ctx, g, index); err != nil {
		return "", snapshotIndex{}, err
	}
	idx, err = readIndex(index)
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
	r.folders = w.trees
	return id, idx, nil
}

func (r *Repo) stage(ctx context.Context, g *git, index string) error {
	if _, err := os.Stat(index); errors.Is(err, fs.ErrNotExist) {
		return addAll(ctx, g, "-c", packEveryFile)
	} else if err != nil {
		return fmt.Errorf("reading the snapshot index: %w", err)
	}
	if r.folders <= scanFolderLimit {
		return addAll(ctx, g)
	}
	changed, err := status(ctx, g)
	switch {
	case err != nil:
		return err
	case len(changed) == 0:
		return nil
	case len(changed) > pathspecLimit:
		return addAll(ctx, g)
	}
	list := []byte(strings.Join(changed, "\x00") + "\x00")
	return ignoreUnreadable(g.run(ctx, list, "add", "-A", "--ignore-errors", "--pathspec-from-file=-", "--pathspec-file-nul"))
}

func addAll(ctx context.Context, g *git, settings ...string) error {
	return ignoreUnreadable(g.run(ctx, nil, append(settings, "add", "-A", "--ignore-errors", "--", ".")...))
}

func ignoreUnreadable(_ []byte, err error) error {
	if ge, ok := errors.AsType[*gitError](err); ok && ge.onlyUnreadable() {
		return nil
	}
	return err
}

func status(ctx context.Context, g *git) ([]string, error) {
	out, err := g.run(ctx, nil, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames", "--ignore-submodules=dirty")
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	var changed []string
	for entry := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		if len(entry) < 4 || entry[2] != ' ' {
			return nil, fmt.Errorf("git status printed a line Zest can't read: %q", entry)
		}
		if entry[0] == '?' || entry[1] != ' ' {
			changed = append(changed, string(entry[3:]))
		}
	}
	return changed, nil
}

type change struct {
	oldMode string
	newMode string
}

func diff(ctx context.Context, g *git, from, to string) (map[string]change, error) {
	out, err := g.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--raw", from, to)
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
	return changes, nil
}

const absent = "000000"

const (
	packEveryFile         = "core.bigFileThreshold=1"
	sizeLimit       int64 = 200 << 20
	scanFolderLimit       = 512
	pathspecLimit         = 256
)

func (r *Repo) Plan(ctx context.Context, target domain.Undoable) (domain.UndoPlan, error) {
	if target.Previous != nil {
		return r.planCopy(target)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*takeTimeout)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	return r.plan(ctx, g, target)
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
	changes, err := diff(ctx, g, from, to)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(changes)), nil
}

func (r *Repo) plan(ctx context.Context, g *git, target domain.Undoable) (domain.UndoPlan, error) {
	now, _, err := r.take(ctx, g)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	changed, err := diff(ctx, g, target.Before, target.After)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	drifted, err := diff(ctx, g, target.After, now)
	if err != nil {
		return domain.UndoPlan{}, err
	}
	p := domain.UndoPlan{Target: target}
	for _, name := range slices.Sorted(maps.Keys(changed)) {
		c := changed[name]
		switch _, moved := drifted[name]; {
		case moved:
			p.Conflicts = append(p.Conflicts, name)
		case c.oldMode == absent:
			p.Remove = append(p.Remove, name)
		case c.newMode == absent:
			p.BringBack = append(p.BringBack, name)
		default:
			p.Restore = append(p.Restore, name)
		}
	}
	return p, nil
}

func (r *Repo) Undo(ctx context.Context, shown domain.UndoPlan, overwrite bool) (domain.UndoRecord, error) {
	if shown.Target.Previous != nil {
		return r.undoCopy(shown, overwrite)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 4*takeTimeout)
	defer cancel()
	g, err := r.open(ctx)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	p, err := r.plan(ctx, g, shown.Target)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	if !samePlan(p, shown) {
		return domain.UndoRecord{}, ErrPlanChanged
	}
	rec := domain.UndoRecord{ID: p.Target.ID, Restored: p.Restore, Removed: p.Remove, BroughtBack: p.BringBack}
	restore := slices.Concat(p.Restore, p.BringBack)
	remove := slices.Clone(p.Remove)
	if overwrite {
		changed, err := diff(ctx, g, p.Target.Before, p.Target.After)
		if err != nil {
			return domain.UndoRecord{}, err
		}
		for _, name := range p.Conflicts {
			if changed[name].oldMode == absent {
				remove = append(remove, name)
				rec.Removed = append(rec.Removed, name)
			} else {
				restore = append(restore, name)
				rec.Restored = append(rec.Restored, name)
			}
		}
	} else {
		rec.Left = p.Conflicts
	}
	if err := r.remove(ctx, g, p.Target.Before, remove); err != nil {
		return domain.UndoRecord{}, err
	}
	if len(restore) > 0 {
		list := []byte(strings.Join(restore, "\x00") + "\x00")
		if _, err := g.run(ctx, list, "restore", "--source="+p.Target.Before, "--worktree", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return domain.UndoRecord{}, err
		}
	}
	final, _, err := r.take(ctx, g)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	still, err := diff(ctx, g, p.Target.Before, final)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	for _, name := range slices.Concat(restore, remove) {
		if _, ok := still[name]; ok {
			rec.Failed = append(rec.Failed, name)
		}
	}
	slices.Sort(rec.Restored)
	slices.Sort(rec.Removed)
	slices.Sort(rec.Failed)
	return rec, nil
}

func samePlan(a, b domain.UndoPlan) bool {
	return slices.Equal(a.Restore, b.Restore) && slices.Equal(a.Remove, b.Remove) &&
		slices.Equal(a.BringBack, b.BringBack) && slices.Equal(a.Conflicts, b.Conflicts)
}

func (r *Repo) remove(ctx context.Context, g *git, before string, names []string) (err error) {
	if len(names) == 0 {
		return nil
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
	dirs := map[string]bool{}
	for _, name := range names {
		if err := root.Remove(filepath.FromSlash(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing %s: %w", name, err)
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	ordered := slices.Sorted(maps.Keys(dirs))
	slices.Reverse(ordered)
	for _, dir := range ordered {
		if _, err := g.run(ctx, nil, "cat-file", "-e", before+":"+dir); err == nil {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), dir)
		if errors.Is(err, fs.ErrNotExist) || len(entries) > 0 {
			continue
		}
		if err != nil {
			return fmt.Errorf("reading the folder %s: %w", dir, err)
		}
		if err := root.Remove(filepath.FromSlash(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing the empty folder %s: %w", dir, err)
		}
	}
	return nil
}
