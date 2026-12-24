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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

var (
	_ ports.SnapshotStore = (*Store)(nil)
	_ ports.Snapshots     = (*Repo)(nil)
)

type Store struct {
	dir     string
	env     []string
	own     []string
	findGit func(ctx context.Context, root string) (string, error)
	left    func(sessionID string, err error)

	movedGit string
}

func NewStore(dir string, env, own []string, movedGit string, findGit func(ctx context.Context, root string) (string, error), left func(sessionID string, err error)) *Store {
	return &Store{dir: dir, env: env, own: own, movedGit: movedGit, findGit: findGit, left: left}
}

func (s *Store) For(sessionID, root string) ports.Snapshots {
	return &Repo{busy: make(chan struct{}, 1), store: s.dir, env: s.env, own: s.own, movedGit: s.movedGit, id: sessionID, root: root, findGit: s.findGit, left: s.left}
}

func (s *Store) Remove(sessionID string) error {
	if err := checkSessionID(sessionID); err != nil {
		return err
	}
	left, err := finishStopped(filepath.Join(s.dir, sessionID), finishing{})
	if err := errors.Join(notClearedError(left), err); err != nil {
		s.left(sessionID, err)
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
	findGit func(ctx context.Context, root string) (string, error)
	left    func(sessionID string, err error)

	movedGit string

	busy      chan struct{}
	refusing  sync.Mutex
	off       error
	stored    map[string]bool
	modes     map[string]pathModes
	seen      []indexEntry
	seenFiles []seenFile
	seenAt    uint32
	lastModes pathModes
	refused   []string
	spelled   map[string]spelling
	nested    []string
	leftOut   []string
	indexRead bool
	caseRule  caseRule
	ignored   map[string]int64
	special   map[string]bool
	undropped []string
	shut      []string
	takenAt   time.Time
	written   int
	cleared   bool

	notCleared []leftover

	asking     sync.Mutex
	unanswered error
}

func (r *Repo) hold(ctx context.Context) (release func(), err error) {
	select {
	case r.busy <- struct{}{}:
		return func() { <-r.busy }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (r *Repo) open(ctx context.Context) (*git, error) {
	if err := checkSessionID(r.id); err != nil {
		return nil, err
	}
	if _, err := os.Stat(r.root); errors.Is(err, fs.ErrNotExist) {
		return nil, errRootGone
	} else if err != nil {
		return nil, fmt.Errorf("the project folder couldn't be read: %w", err)
	}
	if err := os.MkdirAll(r.store, 0o700); err != nil {
		return nil, fmt.Errorf("creating the snapshots folder: %w", err)
	}
	path, err := r.findGit(ctx, r.root)
	if err != nil {
		if !errors.Is(err, ErrGitUnknown) {
			r.off = err
		}
		return nil, err
	}
	if !r.cleared {
		r.finishStoppedUndos()
	}
	gitDir := filepath.Join(r.store, r.id)
	g := newGit(path, gitDir, r.root, r.env)
	if err := clearStaleLocks(gitDir); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(gitDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("creating the snapshot folder: %w", err)
		}
		if _, err := g.run(ctx, nil, "init", "-q", "--template="); err != nil {
			return nil, err
		}
		r.forgetIndex()
	} else if err != nil {
		return nil, fmt.Errorf("reading the snapshot folder: %w", err)
	}
	if err := r.decideCase(ctx, g); err != nil {
		return nil, err
	}
	if err := r.leaveOut(g); err != nil {
		return nil, err
	}
	return g, nil
}

func (r *Repo) finishStoppedUndos() {
	r.cleared, r.notCleared = true, nil
	here, err := placeOf(r.root)
	if err != nil {
		r.left(r.id, err)
		return
	}
	ids, err := (&Store{dir: r.store}).IDs()
	if err != nil {
		r.left(r.id, err)
		return
	}
	for _, id := range ids {
		left, err := finishStopped(filepath.Join(r.store, id), finishing{here: here, own: id == r.id})
		r.notCleared = append(r.notCleared, left...)
		if err := errors.Join(notClearedError(left), err); err != nil {
			r.left(id, err)
		}
	}
}

func (r *Repo) forgetIndex() {
	r.stored, r.seen, r.seenFiles, r.lastModes, r.indexRead = nil, nil, nil, nil, false
}

func (r *Repo) leaveOut(g *git) error {
	r.shut = r.stillShut()
	if err := r.keepRefused(); err != nil {
		return err
	}
	return r.writeExclude(g.gitDir)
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
			patterns = append(patterns, '/')
			patterns = append(patterns, excludePattern(filepath.ToSlash(rel))...)
			patterns = append(patterns, '\n')
		}
	}
	for _, rel := range slices.Concat(r.refused, r.shut) {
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

const anyControlCharacter = "[[:cntrl:]]"

func excludePattern(rel string) []byte {
	out := make([]byte, 0, len(rel))
	for i := range len(rel) {
		switch c := rel[i]; {
		case c == '\n' || c == '\r':
			out = append(out, anyControlCharacter...)
		case strings.IndexByte("\\*?[]!# ", c) >= 0:
			out = append(out, '\\', c)
		default:
			out = append(out, c)
		}
	}
	return out
}

func (r *Repo) Take(ctx context.Context) (string, error) {
	release, err := r.hold(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	if r.off != nil {
		return "", r.off
	}
	ctx, done := r.stopAtIgnorePipe(ctx)
	defer done()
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
	limited, cancel := withLimit(ctx, takeTimeout+timeFor(r.written))
	defer cancel()
	snap, err := r.take(limited, g)
	if err != nil {
		return "", r.stopOnTimeout(ctx, limited, g, err)
	}
	if err := r.checkIndexed(snap.index); err != nil {
		return "", err
	}
	return snap.id, nil
}

func (r *Repo) first(ctx context.Context, g *git) (string, error) {
	if err := r.checkSize(ctx, g); err != nil {
		return "", r.dropStopped(ctx, g, err)
	}
	snap, err := r.take(ctx, g)
	if err != nil {
		return "", r.dropStopped(ctx, g, err)
	}
	if err := r.checkIndexed(snap.index); err != nil {
		return "", err
	}
	return snap.id, nil
}

func (r *Repo) dropStopped(ctx context.Context, g *git, err error) error {
	if ctx.Err() == nil {
		return err
	}
	r.forgetIndex()
	if rmErr := removeSnapshots(g.gitDir); rmErr != nil {
		rmErr = fmt.Errorf("the session's first snapshot was stopped before it finished, and deleting what it had copied failed: %w", rmErr)
		r.left(r.id, rmErr)
		return rmErr
	}
	return err
}

func removeSnapshots(gitDir string) error {
	entries, err := os.ReadDir(gitDir)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == keptName }) {
		return os.RemoveAll(gitDir)
	}
	var errs []error
	for _, e := range entries {
		if e.Name() != keptName {
			errs = append(errs, os.RemoveAll(filepath.Join(gitDir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

func (r *Repo) checkIndexed(idx snapshotIndex) error {
	if idx.size > sizeLimit {
		r.off = &domain.TooBigError{Limit: sizeLimit}
		return r.off
	}
	return nil
}

func (r *Repo) stopOnTimeout(ctx, limited context.Context, g *git, err error) error {
	if slow, ok := errors.AsType[*domain.TookTooLongError](context.Cause(limited)); ok && ctx.Err() == nil {
		if sizeErr := r.checkSize(ctx, g); sizeErr != nil {
			return sizeErr
		}
		r.off = fmt.Errorf("a snapshot %s, so Zest takes no more snapshots in this session", slow.Took())
		return r.off
	}
	return err
}

func (r *Repo) checkSize(ctx context.Context, g *git) error {
	var total int64
	return r.eachSize(ctx, g, func(_ string, size int64) error {
		if total += size; total > sizeLimit {
			r.off = &domain.TooBigError{Limit: sizeLimit}
			return r.off
		}
		return nil
	})
}

func (r *Repo) eachSize(ctx context.Context, g *git, visit func(name string, size int64) error) error {
	out, err := g.run(ctx, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for name := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		if err := context.Cause(ctx); err != nil {
			return fmt.Errorf("measuring the project's files: %w", err)
		}
		if len(name) == 0 {
			continue
		}
		info, err := lstatIn(r.root, string(name))
		if info == nil && err == nil || errors.Is(err, fs.ErrPermission) {
			continue
		}
		if err != nil {
			return fmt.Errorf("measuring the project's files: %w", err)
		}
		if err := visit(string(name), info.Size()); err != nil {
			return err
		}
	}
	return nil
}

type taken struct {
	id    string
	index snapshotIndex
}

func (r *Repo) take(ctx context.Context, g *git) (snap taken, err error) {
	defer func() {
		if err == nil || ctx.Err() == nil {
			return
		}
		if leftErr := errors.Join(removeLock(g.gitDir), removePartialPacks(g.gitDir)); leftErr != nil {
			r.left(r.id, leftErr)
		}
	}()
	index := filepath.Join(g.gitDir, "index")
	if err := r.dropNested(ctx, g); err != nil {
		return taken{}, err
	}
	r.indexRead = false
	if r.seen == nil {
		if err := r.recallLastTake(ctx, g, index); err != nil {
			return taken{}, err
		}
	}
	started := time.Now()
	var ignored map[string]int64
	var ignoredErr error
	var wg sync.WaitGroup
	wg.Go(func() { ignored, ignoredErr = r.listIgnored(ctx, g, started) })
	unseen, err := r.addAll(ctx, g)
	wg.Wait()
	if err := errors.Join(err, ignoredErr); err != nil {
		return taken{}, err
	}
	idx, err := r.withoutNested(index)
	if err != nil {
		return taken{}, err
	}
	if g.foldsCase || mayHaveAliases(idx.entries) {
		if idx.entries, err = r.asSpelled(ctx, idx.entries); err != nil {
			return taken{}, err
		}
	}
	reading, err := r.readModes(ctx, index, idx.entries, unseen)
	if err != nil {
		return taken{}, err
	}
	if r.stored == nil {
		r.stored = map[string]bool{}
	}
	w := treeWriter{objects: filepath.Join(g.gitDir, "objects"), stored: r.stored, waiting: map[string]looseObject{}}
	id, err := w.write(reading.entries)
	if err != nil {
		return taken{}, err
	}
	blob := r.addModes(&w, reading.modes)
	if err := w.store(ctx); err != nil {
		return taken{}, err
	}
	if blob != "" {
		id += modesSeparator + blob
	}
	r.ignored, r.takenAt, r.written = ignored, time.Now(), 0
	if err := r.writeLastTake(g.gitDir, id); err != nil {
		return taken{}, err
	}
	return taken{id: id, index: idx}, nil
}

func (r *Repo) addModes(w *treeWriter, modes pathModes) string {
	if len(modes) == 0 {
		return ""
	}
	blob := hex.EncodeToString(w.add("blob", encodeModes(modes)))
	r.remember(blob, modes)
	return blob
}

func (r *Repo) addAll(ctx context.Context, g *git) (unreadable, error) {
	if err := errors.Join(r.leaveOut(g), r.dropSpecial(ctx, g)); err != nil {
		return unreadable{}, err
	}
	var firstGone time.Time
	for {
		started := time.Now()
		adding, done := r.stopAtSilentRepository(ctx, g)
		_, messages, err := g.output(adding, nil, "-c", packEveryFile, "add", "-A", "--ignore-errors", "--no-warn-embedded-repo", "--", ".")
		done()
		if silent, ok := errors.AsType[*silentRepositoryError](err); ok && ctx.Err() == nil {
			r.refuse(silent.path)
			if err := errors.Join(removeLock(g.gitDir), removePartialPacks(g.gitDir), r.writeExclude(g.gitDir)); err != nil {
				return unreadable{}, err
			}
			continue
		}
		ge, failed := errors.AsType[*gitError](err)
		if !failed && err != nil {
			return unreadable{}, err
		}
		if failed && ge.metGoneFile() && (firstGone.IsZero() || time.Since(firstGone) < goneTimeout) && hasTimeFor(ctx, spareTries*time.Since(started)+goneWait) {
			if firstGone.IsZero() {
				firstGone = time.Now()
			}
			pause(ctx, goneWait)
			continue
		}
		var unseen unreadable
		if messages != "" || len(r.shut) > 0 {
			var findErr error
			if unseen, findErr = r.findUnreadable(ctx, g); findErr != nil {
				return unreadable{}, findErr
			}
		}
		if failed {
			ge.stderr = unseen.oneLineEach(ge.stderr)
		}
		if !failed || ge.onlyUnreadable() {
			special, err := r.stillSpecial()
			unseen.files = append(unseen.files, special...)
			unseen.folders = slices.Compact(slices.Sorted(slices.Values(slices.Concat(unseen.folders, r.shut))))
			return unseen, err
		}
		fresh := len(unseen.special) > 0
		for _, shown := range ge.refusedPaths() {
			for _, rel := range unseen.named(shown, r.refused) {
				if !slices.Contains(r.refused, rel) {
					r.refuse(rel)
					fresh = true
				}
			}
		}
		for _, folder := range unseen.folders {
			if folder != rootFolder && !slices.Contains(r.shut, folder) {
				r.shut = append(r.shut, folder)
				fresh = true
			}
		}
		if !fresh {
			return unreadable{}, err
		}
		r.indexRead = false
		r.noteSpecial(unseen.special)
		if !hasTimeFor(ctx, spareTries*time.Since(started)) {
			return unreadable{}, err
		}
		if err := errors.Join(r.writeExclude(g.gitDir), r.dropSpecial(ctx, g), r.dropNested(ctx, g)); err != nil {
			return unreadable{}, err
		}
	}
}

const (
	packEveryFile       = "core.bigFileThreshold=1"
	sizeLimit     int64 = 200 << 20
)

func (r *Repo) Changed(ctx context.Context, from, to string) ([]string, error) {
	names, _, err := r.changed(ctx, from, to)
	return names, err
}

func (r *Repo) ChangedAmong(ctx context.Context, from, to string, names []string) (string, error) {
	changed, g, err := r.changed(ctx, from, to)
	if err != nil {
		return "", err
	}
	keys := make(map[string]bool, len(changed))
	for _, name := range changed {
		keys[g.key(name)] = true
	}
	for _, name := range names {
		if keys[g.key(name)] {
			return name, nil
		}
	}
	return "", nil
}

func (r *Repo) changed(ctx context.Context, from, to string) (names []string, g *git, err error) {
	release, err := r.hold(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	defer func() { err = onlyTooLong(err) }()
	ctx, cancel := withLimit(ctx, takeTimeout)
	defer cancel()
	if g, err = r.open(ctx); err != nil {
		return nil, nil, err
	}
	older, err := r.layoutOf(ctx, g, from)
	if err != nil {
		return nil, nil, err
	}
	newer, err := r.layoutOf(ctx, g, to)
	if err != nil {
		return nil, nil, err
	}
	changes, err := r.diff(ctx, g, older, newer)
	if err != nil {
		return nil, nil, err
	}
	return slices.Sorted(maps.Keys(changes)), g, nil
}

func (r *Repo) refuse(rel string) {
	r.refusing.Lock()
	defer r.refusing.Unlock()
	r.refused = append(r.refused, rel)
}

func (r *Repo) keepRefused() error {
	r.refusing.Lock()
	defer r.refusing.Unlock()
	still := make([]string, 0, len(r.refused))
	for _, rel := range r.refused {
		refused, err := r.stillRefused(rel)
		if err != nil {
			return err
		}
		if refused {
			still = append(still, rel)
		}
	}
	r.refused = still
	return nil
}

func (r *Repo) stillRefused(rel string) (bool, error) {
	info, err := lstatIn(r.root, rel)
	if errors.Is(err, fs.ErrPermission) {
		return true, nil
	}
	if err != nil || info == nil {
		return false, err
	}
	if !info.IsDir() {
		return true, nil
	}
	git, err := lstatIn(r.root, rel+"/"+gitFolder)
	if errors.Is(err, fs.ErrPermission) {
		return true, nil
	}
	return git != nil, err
}

func (r *Repo) LeftOut() []string {
	r.refusing.Lock()
	defer r.refusing.Unlock()
	return slices.Clone(r.refused)
}

func (r *Repo) Diff(ctx context.Context, from, to, path string) (diff string, err error) {
	release, err := r.hold(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	defer func() { err = onlyTooLong(err) }()
	ctx, cancel := withLimit(ctx, takeTimeout)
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

func removeLock(gitDir string) error {
	if err := os.Remove(filepath.Join(gitDir, "index.lock")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the lock git left when it was stopped: %w", err)
	}
	return nil
}

func removePartialPacks(gitDir string) error {
	packs, err := filesIn(filepath.Join(gitDir, "objects", "pack"), func(name string) bool { return strings.HasPrefix(name, "tmp_") })
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range packs {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing the pack git left when it was stopped: %w", err))
		}
	}
	return errors.Join(errs...)
}
