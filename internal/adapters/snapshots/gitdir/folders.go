package gitdir

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	rootFolder                = "./"
	treeEntry                 = "040000"
	linkEntry                 = "120000"
	gitFolder                 = ".git"
	ownerSearch   fs.FileMode = 0o100
	ownerWrite    fs.FileMode = 0o200
	ownerAll      fs.FileMode = 0o700
	privateFolder fs.FileMode = 0o700
)

func foldersAbove(name string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if name == rootFolder || !yield(rootFolder) {
			return
		}
		inside := strings.TrimSuffix(name, "/")
		for i := range len(inside) {
			if inside[i] == '/' && !yield(inside[:i+1]) {
				return
			}
		}
	}
}

func indexFolders(entries []indexEntry) []string {
	folders := []string{rootFolder}
	last := ""
	for _, e := range entries {
		folder := e.name[:strings.LastIndexByte(e.name, '/')+1]
		if folder == last {
			continue
		}
		for i := range len(folder) {
			if folder[i] == '/' && !strings.HasPrefix(last, folder[:i+1]) {
				folders = append(folders, folder[:i+1])
			}
		}
		last = folder
	}
	return folders
}

type layout struct {
	id      string
	tree    string
	modes   pathModes
	folders map[string]bool
	files   map[string]storedFile
}

type storedFile struct {
	mode string
	id   string
}

func (l *layout) has(folder string) bool {
	_, listed := l.modes[folder]
	return listed || l.folders[folder]
}

func (r *Repo) layoutOf(ctx context.Context, g *git, id string) (*layout, error) {
	tree, err := treeOf(id)
	if err != nil {
		return nil, err
	}
	modes, err := r.modesOf(ctx, g, id)
	if err != nil {
		return nil, err
	}
	return &layout{id: id, tree: tree, modes: modes}, nil
}

func (l *layout) list(ctx context.Context, g *git) error {
	if l.files != nil {
		return nil
	}
	out, err := g.run(ctx, nil, "ls-tree", "-r", "-t", "-z", l.tree)
	if err != nil {
		return err
	}
	folders, files := map[string]bool{rootFolder: true}, map[string]storedFile{}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if line == "" {
			continue
		}
		meta, name, found := strings.Cut(line, "\t")
		fields := strings.Fields(meta)
		if !found || len(fields) != 3 {
			return fmt.Errorf("git ls-tree printed a line Zest can't read: %q", line)
		}
		if fields[0] == treeEntry {
			folders[name+"/"] = true
		} else {
			files[name] = storedFile{mode: fields[0], id: fields[2]}
		}
	}
	l.folders, l.files = folders, files
	return nil
}

type folderKind int

const (
	folderMissing folderKind = iota
	folderReal
	folderReplaced
	folderHidden
)

type folderState struct {
	kind folderKind
	mode fs.FileMode
}

type project struct {
	dir    string
	root   *os.Root
	seen   map[string]folderState
	listed map[string]*spelling
	folds  bool
}

func openProject(dir string, foldsCase bool) (*project, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening the project folder: %w", err)
	}
	return &project{dir: dir, root: root, seen: map[string]folderState{}, listed: map[string]*spelling{}, folds: foldsCase}, nil
}

func (p *project) close() error {
	if err := p.root.Close(); err != nil {
		return fmt.Errorf("closing the project folder: %w", err)
	}
	return nil
}

func (p *project) forget() {
	clear(p.seen)
	clear(p.listed)
}

func localPath(name string) string {
	return filepath.FromSlash(strings.TrimSuffix(name, "/"))
}

func (p *project) folder(name string) (folderState, error) {
	for above := range foldersAbove(name) {
		state, err := p.look(above)
		if err != nil || state.kind != folderReal {
			return state, err
		}
	}
	return p.look(name)
}

func (p *project) look(name string) (folderState, error) {
	if state, ok := p.seen[name]; ok {
		return state, nil
	}
	info, err := p.root.Lstat(localPath(name))
	var state folderState
	switch {
	case errors.Is(err, fs.ErrNotExist):
		state.kind = folderMissing
	case errors.Is(err, fs.ErrPermission):
		return folderState{kind: folderHidden}, nil
	case err != nil:
		return folderState{}, fmt.Errorf("reading the folder %s: %w", name, cause(err))
	case info.IsDir():
		state = folderState{kind: folderReal, mode: info.Mode() & keptModeBits}
	default:
		state.kind = folderReplaced
	}
	p.seen[name] = state
	return state, nil
}

func (p *project) lstat(name string) (fs.FileInfo, error) {
	if above, err := p.replacedAbove(name); err != nil || above != "" {
		return nil, err
	}
	info, err := p.root.Lstat(localPath(name))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, cause(err))
	}
	return info, nil
}

func (p *project) entries(folder string) ([]fs.DirEntry, error) {
	listed, err := fs.ReadDir(p.root.FS(), filepath.ToSlash(localPath(folder)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
		return nil, fmt.Errorf("listing the folder %s: %w", folder, cause(err))
	}
	return listed, nil
}

func (p *project) spelled(name string, made func(name string) bool) (string, error) {
	if info, err := p.lstat(name); err != nil || info == nil {
		return name, err
	}
	actual := ""
	for part := range strings.SplitSeq(strings.TrimSuffix(name, "/"), "/") {
		parent := cmp.Or(actual, rootFolder)
		names, ok := p.listed[parent]
		if !ok {
			listed, err := p.entries(parent)
			if err != nil {
				return name, err
			}
			found := newSpelling(listed, p.folds)
			names = &found
			p.listed[parent] = names
		}
		base, err := names.of(part, func(base string) (fs.FileInfo, error) { return p.lstat(actual + base) })
		if errors.Is(err, errSeveralNames) {
			base, err = names.onlyOne(func(base string) bool { return made(actual + base) })
		}
		if errors.Is(err, errSeveralNames) {
			return name, nil
		}
		if err != nil {
			return name, err
		}
		actual += base + "/"
	}
	if domain.IsFolder(name) {
		return actual, nil
	}
	return strings.TrimSuffix(actual, "/"), nil
}

func (p *project) replacedAbove(name string) (string, error) {
	for above := range foldersAbove(name) {
		state, err := p.look(above)
		if err != nil {
			return "", err
		}
		if state.kind == folderReplaced {
			return strings.TrimSuffix(above, "/"), nil
		}
		if state.kind != folderReal {
			break
		}
	}
	return "", nil
}

var errFolderReplaced = errors.New("isn't a folder now")

func (p *project) within(name string, work func(dir *os.Root, base string) error) (err error) {
	var parent fs.FileInfo
	for folder := range foldersAbove(name) {
		if parent, err = p.root.Lstat(localPath(folder)); err != nil {
			return cause(err)
		}
		if !parent.IsDir() {
			return fmt.Errorf("%s %w", strings.TrimSuffix(folder, "/"), errFolderReplaced)
		}
	}
	above := path.Dir(name)
	dir, err := p.root.OpenRoot(localPath(above))
	if err != nil {
		return cause(err)
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	opened, err := dir.Lstat(".")
	if err != nil {
		return cause(err)
	}
	if !os.SameFile(opened, parent) {
		return fmt.Errorf("%s %w", above, errFolderReplaced)
	}
	return work(dir, path.Base(name))
}

func (p *project) closedAround(name string, err error) string {
	if !errors.Is(err, fs.ErrPermission) {
		return ""
	}
	above := slices.Collect(foldersAbove(name))
	for i, folder := range above {
		need := mayRead | mayEnter
		if i == len(above)-1 {
			need |= mayWrite
		}
		if !allows(p.dir, folder, need) {
			return folder
		}
	}
	return ""
}

func (p *project) withAdvice(name string, err error) error {
	if folder := p.closedAround(name, err); folder != "" {
		return domain.UndoErrorf("%w; open the folder %s, then run `/undo` again", err, folder)
	}
	return err
}

func (p *project) modeNotBack(folder string) error {
	return fmt.Errorf("putting back the mode of the folder %s: %w", folder, p.withAdvice(folder, fs.ErrPermission))
}

func (p *project) toDeleteByHand(folder string, err error) error {
	if closed := p.closedAround(folder, err); closed != "" {
		return fmt.Errorf("%w; open the folder %s, then delete %s yourself", err, closed, folder)
	}
	return fmt.Errorf("%w; delete it yourself", err)
}

func (p *project) removeFolder(name string) error {
	return p.within(strings.TrimSuffix(name, "/"), func(dir *os.Root, base string) error {
		info, err := dir.Lstat(base)
		if err == nil && !info.IsDir() {
			err = syscall.ENOTDIR
		}
		if err == nil {
			err = dir.Remove(base + string(os.PathSeparator))
		}
		return cause(err)
	})
}

func handOpenedToDisk(dir *os.Root) error {
	folder, err := dir.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(folderToDisk(folder), folder.Close())
}

func (p *project) handFoldersToDisk(names []string) error {
	folders := map[string]bool{}
	for _, name := range names {
		for folder := range foldersAbove(name) {
			folders[folder] = true
		}
	}
	for folder := range folders {
		err := p.within(folder+".", func(dir *os.Root, _ string) error { return handOpenedToDisk(dir) })
		if err != nil && !isGone(err) {
			return err
		}
	}
	return nil
}

func (p *project) pathBeside(name, other string) string {
	return filepath.Join(p.dir, localPath(path.Dir(name)), other)
}

func isGone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, errFolderReplaced)
}

func (p *project) setMode(name string, mode fs.FileMode) error {
	delete(p.seen, name)
	if err := p.root.Chmod(localPath(name), mode); err != nil {
		return fmt.Errorf("setting the mode of the folder %s: %w", name, cause(err))
	}
	state, err := p.look(name)
	if err != nil {
		return err
	}
	if state.kind != folderReal || state.mode != mode {
		return fmt.Errorf("setting the mode of the folder %s to %04o: the system left it at %04o", name, unixMode(mode), unixMode(state.mode))
	}
	return nil
}

type folderKeeper struct {
	*project
	work   *undoWork
	kept   *keptFolder
	record *undoing
	wanted map[string]bool
	final  map[string]fs.FileMode
	made   map[string]bool
}

func newFolderKeeper(p *project, work *undoWork, kept *keptFolder, record *undoing, wanted []string) *folderKeeper {
	k := &folderKeeper{project: p, work: work, kept: kept, record: record, wanted: map[string]bool{}, final: map[string]fs.FileMode{}, made: map[string]bool{}}
	for _, name := range wanted {
		k.wanted[name] = true
	}
	return k
}

func (k *folderKeeper) openFor(restore, remove []string) error {
	var errs []error
	for _, name := range restore {
		errs = append(errs, k.reach(name, false))
	}
	for _, name := range remove {
		errs = append(errs, k.reach(name, true))
	}
	for _, name := range slices.Sorted(maps.Keys(k.wanted)) {
		errs = append(errs, k.reach(name, false))
		state, err := k.folder(name)
		if errs = append(errs, err); err == nil && state.kind == folderReal {
			k.final[name] = k.work.before.modes.of(name)
		}
	}
	return errors.Join(errs...)
}

func (k *folderKeeper) reach(name string, removing bool) error {
	above := slices.Collect(foldersAbove(name))
	for i, folder := range above {
		state, err := k.look(folder)
		if err != nil {
			return err
		}
		goes := state.kind == folderMissing && !removing || state.kind == folderReal && removing && !k.work.before.has(folder)
		if goes && i > 0 {
			if err := k.open(above[i-1], ownerAll); err != nil {
				return err
			}
		}
		if state.kind != folderReal {
			return nil
		}
		need := ownerRead | ownerSearch
		if i == len(above)-1 && !domain.IsFolder(name) {
			need = ownerAll
		}
		if err := k.open(folder, need); err != nil {
			return err
		}
	}
	return nil
}

func (k *folderKeeper) open(folder string, need fs.FileMode) error {
	state, err := k.look(folder)
	if err != nil || state.mode&need == need {
		return err
	}
	if _, ok := k.final[folder]; !ok {
		switch {
		case k.wanted[folder]:
			k.final[folder] = k.work.before.modes.of(folder)
		case k.work.asTheTaskLeftIt(folder, state.mode):
			k.final[folder] = state.mode
		default:
			return nil
		}
	}
	if err := k.record.opens(folder, state.mode|need, k.final[folder]); err != nil {
		return err
	}
	return k.setMode(folder, state.mode|need)
}

func (k *folderKeeper) respell(names []string) error {
	var errs []error
	seen := map[string]bool{}
	for _, name := range names {
		parent := rootFolder
		for folder := range foldersAbove(name) {
			if folder != rootFolder && !seen[folder] {
				seen[folder] = true
				errs = append(errs, k.respellFolder(parent, folder))
			}
			if state, err := k.look(folder); err != nil || state.kind != folderReal {
				errs = append(errs, err)
				break
			}
			parent = folder
		}
	}
	return errors.Join(errs...)
}

func (k *folderKeeper) respellFolder(parent, folder string) error {
	state, err := k.look(folder)
	if err != nil || state.kind != folderReal {
		return err
	}
	spelled, err := k.spelled(folder, func(string) bool { return false })
	if err != nil || spelled == folder {
		return err
	}
	if err := k.open(parent, ownerAll); err != nil {
		return err
	}
	if err := k.root.Rename(localPath(spelled), localPath(folder)); err != nil {
		return fmt.Errorf("giving the folder %s its name back: %w", folder, k.withAdvice(folder, cause(err)))
	}
	clear(k.listed)
	return nil
}

func (k *folderKeeper) makeMissing(names []string) error {
	var errs []error
	for _, name := range names {
		for folder := range foldersAbove(name) {
			state, err := k.look(folder)
			if err == nil && state.kind == folderMissing {
				if err = k.record.makes(folder, k.work.before.modes.of(folder)); err == nil {
					err = k.root.Mkdir(localPath(folder), privateFolder)
				}
				if err == nil {
					delete(k.seen, folder)
					k.made[folder], k.final[folder] = true, k.work.before.modes.of(folder)
					continue
				}
				err = fmt.Errorf("making the folder %s: %w", folder, k.withAdvice(folder, cause(err)))
			}
			if err != nil || state.kind != folderReal {
				errs = append(errs, err)
				break
			}
		}
	}
	return errors.Join(errs...)
}

func (k *folderKeeper) finish() (failed []string, err error) {
	k.forget()
	var errs []error
	for _, name := range deepestFirst(maps.Keys(k.final)) {
		if err := k.leave(name); err != nil {
			errs, failed = append(errs, err), append(failed, name)
		}
	}
	return failed, fewErrors(errs)
}

func (k *folderKeeper) leave(name string) error {
	state, err := k.folder(name)
	if err != nil {
		return err
	}
	if state.kind == folderHidden {
		return k.modeNotBack(name)
	}
	if state.kind != folderReal {
		return nil
	}
	if k.made[name] {
		inside, err := fs.ReadDir(k.root.FS(), filepath.ToSlash(localPath(name)))
		if err != nil {
			return fmt.Errorf("reading the folder %s: %w", name, cause(err))
		}
		if len(inside) == 0 {
			delete(k.seen, name)
			switch err := k.removeFolder(name); {
			case err == nil:
				return nil
			case !isFilled(err):
				return fmt.Errorf("removing the empty folder %s: %w", name, k.withAdvice(name, err))
			}
		}
	}
	if state.mode == k.final[name] {
		return nil
	}
	return k.setMode(name, k.final[name])
}

func deepestFirst(names iter.Seq[string]) []string {
	return slices.SortedFunc(names, func(a, b string) int { return strings.Compare(depthKey(b), depthKey(a)) })
}

func topFirst(names []string) []string {
	return slices.SortedFunc(slices.Values(names), func(a, b string) int { return strings.Compare(depthKey(a), depthKey(b)) })
}

func depthKey(folder string) string {
	return strings.TrimPrefix(folder, rootFolder)
}
