package osroot

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
)

const (
	folderPerm = 0o777
	newFile    = 0o666
	keptBits   = fs.ModePerm | fs.ModeSticky
	tempSuffix = ".tmp"
	tempRandom = 12
)

type Editor struct{}

var _ ports.FileEditor = (*Editor)(nil)

func New() *Editor {
	return &Editor{}
}

func (e *Editor) Locate(root, path string) (_ domain.FileLocation, err error) {
	loc := domain.FileLocation{Root: root, Path: filepath.Clean(path)}
	rel, relErr := filepath.Rel(root, loc.Path)
	if relErr != nil || !filepath.IsLocal(rel) {
		var ok bool
		if rel, ok = relByIdentity(root, loc.Path); !ok {
			return loc, nil
		}
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return domain.FileLocation{}, fmt.Errorf("opening the project folder: %w", err)
	}
	defer func() {
		if cerr := r.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the project folder: %w", cerr))
		}
	}()
	existing, reachable := deepestExisting(r, filepath.Dir(rel))
	if !reachable {
		return loc, nil
	}
	loc.Inside, loc.Rel, loc.Resolved = true, rel, rel
	resolved, ok, err := resolve(root, existing, rel)
	if err != nil {
		return domain.FileLocation{}, err
	}
	if ok {
		loc.Resolved = resolved
	}
	return loc, nil
}

func relByIdentity(root, path string) (string, bool) {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", false
	}
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, rootInfo) {
			return rest, rest != "" && filepath.IsLocal(rest)
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

func deepestExisting(r *os.Root, dir string) (string, bool) {
	for {
		_, err := r.Stat(dir)
		if err == nil {
			return dir, true
		}
		if !errors.Is(err, fs.ErrNotExist) || dir == "." {
			return "", false
		}
		dir = filepath.Dir(dir)
	}
}

func resolve(root, existing, rel string) (string, bool, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false, fmt.Errorf("resolving the project folder: %w", err)
	}
	realDir, err := filepath.EvalSymlinks(filepath.Join(root, existing))
	if err != nil {
		return "", false, fmt.Errorf("resolving %s: %w", existing, err)
	}
	dirRel, err := filepath.Rel(realRoot, realDir)
	if err != nil || !filepath.IsLocal(dirRel) {
		return "", false, nil
	}
	rest, err := filepath.Rel(existing, rel)
	if err != nil {
		return "", false, fmt.Errorf("placing %s under %s: %w", rel, existing, err)
	}
	return filepath.Join(dirRel, rest), true, nil
}

func (e *Editor) Read(loc domain.FileLocation, limit int64) (_ domain.FileState, err error) {
	r, name, err := open(loc, false)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.FileState{Kind: domain.FileMissing}, nil
	}
	if err != nil {
		return domain.FileState{}, err
	}
	defer closeRoot(r, &err)
	return readState(r, name, limit)
}

func closeRoot(r *os.Root, err *error) {
	if cerr := r.Close(); cerr != nil {
		*err = errors.Join(*err, fmt.Errorf("closing the folder %s: %w", r.Name(), cerr))
	}
}

func removeTemp(r *os.Root, tmp string) error {
	if err := r.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the temporary file %s: %w", tmp, err)
	}
	return nil
}

func (e *Editor) Write(plan domain.EditPlan) (notes []string, err error) {
	create := plan.Expect.Kind == domain.FileMissing
	if !create && plan.Expect.Kind != domain.FileRegular {
		return nil, errors.New("only a regular file or a new file can be written")
	}
	r, name, err := open(plan.Location, create)
	if err != nil {
		return nil, err
	}
	written := false
	defer func() {
		cerr := r.Close()
		switch {
		case cerr == nil:
		case written:
			notes = append(notes, fmt.Sprintf("the file was written, but closing its folder failed: %v", cerr))
		default:
			err = errors.Join(err, fmt.Errorf("closing the folder %s: %w", r.Name(), cerr))
		}
	}()
	dir := filepath.Dir(name)
	if create {
		if err := r.MkdirAll(dir, folderPerm); err != nil {
			return nil, fmt.Errorf("creating the parent folders: %w", err)
		}
	}
	tmp, notes, err := writeTemp(r, name, plan)
	if err != nil {
		return nil, err
	}
	current, err := readState(r, name, plan.Expect.Size)
	if err != nil {
		return nil, errors.Join(err, removeTemp(r, tmp))
	}
	if !current.Same(plan.Expect) {
		return nil, errors.Join(domain.ErrFileChanged, removeTemp(r, tmp))
	}
	if err := r.Rename(tmp, name); err != nil {
		return nil, errors.Join(fmt.Errorf("replacing the file: %w", err), removeTemp(r, tmp))
	}
	written = true
	if err := syncDir(r, dir); err != nil {
		notes = append(notes, fmt.Sprintf("the file was written, but %v, so the change may not survive a crash of the computer", err))
	}
	return notes, nil
}

func (e *Editor) RemoveLeftovers(path string) (err error) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	r, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening %s to remove an interrupted edit's temporary file: %w", dir, err)
	}
	defer closeRoot(r, &err)
	pattern := tempPrefix(base) + "*" + tempSuffix
	matches, err := fs.Glob(r.FS(), pattern)
	if err != nil {
		return fmt.Errorf("looking for an interrupted edit's temporary file in %s: %w", dir, err)
	}
	for _, m := range matches {
		info, err := r.Lstat(m)
		if err != nil {
			return fmt.Errorf("checking %s: %w", filepath.Join(dir, m), err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := removeTemp(r, m); err != nil {
			return err
		}
	}
	return nil
}

func open(loc domain.FileLocation, makeParent bool) (*os.Root, string, error) {
	if loc.Inside {
		r, err := os.OpenRoot(loc.Root)
		if err != nil {
			return nil, "", fmt.Errorf("opening the project folder: %w", err)
		}
		return r, loc.Rel, nil
	}
	dir := filepath.Dir(loc.Path)
	if makeParent {
		if err := os.MkdirAll(dir, folderPerm); err != nil {
			return nil, "", fmt.Errorf("creating the parent folders: %w", err)
		}
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	return r, filepath.Base(loc.Path), nil
}

func readState(r *os.Root, name string, limit int64) (_ domain.FileState, err error) {
	info, err := r.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.FileState{Kind: domain.FileMissing}, nil
	}
	if err != nil {
		return domain.FileState{}, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := r.Readlink(name)
		if err != nil {
			return domain.FileState{}, err
		}
		return domain.FileState{Kind: domain.FileSymlink, LinkTarget: target, Mode: info.Mode()}, nil
	}
	if !info.Mode().IsRegular() {
		return domain.FileState{Kind: domain.FileOther, Mode: info.Mode()}, nil
	}
	f, err := r.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return domain.FileState{}, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing %s: %w", name, cerr))
		}
	}()
	fi, err := f.Stat()
	if err != nil {
		return domain.FileState{}, err
	}
	if !fi.Mode().IsRegular() {
		return domain.FileState{Kind: domain.FileOther, Mode: fi.Mode()}, nil
	}
	id := identify(fi)
	state := domain.FileState{Kind: domain.FileRegular, Mode: fi.Mode(), Size: fi.Size(), Device: id.device, Inode: id.inode, Links: id.links, Group: id.group}
	if fi.Size() > limit {
		state.TooLarge = true
		return state, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return domain.FileState{}, err
	}
	if int64(len(data)) > limit {
		state.TooLarge = true
		return state, nil
	}
	sum := sha256.Sum256(data)
	state.Content, state.SHA256 = data, hex.EncodeToString(sum[:])
	return state, nil
}

func tempPrefix(base string) string {
	return "." + base + ".zest-"
}

func writeTemp(r *os.Root, name string, plan domain.EditPlan) (string, []string, error) {
	tmp := filepath.Join(filepath.Dir(name), tempPrefix(filepath.Base(name))+strings.ToLower(rand.Text()[:tempRandom])+tempSuffix)
	perm := fs.FileMode(newFile)
	if plan.Expect.Kind == domain.FileRegular {
		perm = plan.Expect.Mode & keptBits
	}
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, perm&fs.ModePerm)
	if err != nil {
		return "", nil, fmt.Errorf("creating a temporary file in the file's folder, which must be writable: %w", err)
	}
	notes, err := fill(f, plan, perm)
	if cerr := f.Close(); cerr != nil {
		err = errors.Join(err, cerr)
	}
	if err != nil {
		return "", nil, errors.Join(fmt.Errorf("writing a temporary file: %w", err), removeTemp(r, tmp))
	}
	return tmp, notes, nil
}

func fill(f *os.File, plan domain.EditPlan, perm fs.FileMode) ([]string, error) {
	if _, err := f.Write(plan.Content); err != nil {
		return nil, err
	}
	var notes []string
	if plan.Expect.Kind == domain.FileRegular {
		note, err := keepGroup(f, plan.Expect.Group)
		if err != nil {
			return nil, err
		}
		if note != "" {
			notes = append(notes, note)
		}
		if err := f.Chmod(perm); err != nil {
			return nil, err
		}
	}
	return notes, f.Sync()
}

func keepGroup(f *os.File, group uint32) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	now := identify(info).group
	if now == group {
		return "", nil
	}
	err = f.Chown(-1, int(group))
	switch {
	case err == nil:
		return "", nil
	case errors.Is(err, fs.ErrPermission):
		return fmt.Sprintf("its group is now %d instead of %d, since the system doesn't let you give a file group %d", now, group, group), nil
	}
	return "", fmt.Errorf("keeping the file's group %d: %w", group, err)
}

func syncDir(r *os.Root, dir string) error {
	d, err := r.Open(dir)
	if err != nil {
		return fmt.Errorf("opening its folder to make it durable failed: %w", err)
	}
	serr := d.Sync()
	if serr != nil {
		serr = fmt.Errorf("syncing its folder to make it durable failed: %w", serr)
	}
	if cerr := d.Close(); cerr != nil {
		serr = errors.Join(serr, fmt.Errorf("closing its folder failed: %w", cerr))
	}
	return serr
}
