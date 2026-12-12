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
	"syscall"

	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
)

const (
	folderPerm = 0o777
	newFile    = 0o666
	keptBits   = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky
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
		return loc, nil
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

func (e *Editor) Write(plan domain.EditPlan) (err error) {
	create := plan.Expect.Kind == domain.FileMissing
	if !create && plan.Expect.Kind != domain.FileRegular {
		return errors.New("only a regular file or a new file can be written")
	}
	r, name, err := open(plan.Location, create)
	if err != nil {
		return err
	}
	defer closeRoot(r, &err)
	dir := filepath.Dir(name)
	if create {
		if err := r.MkdirAll(dir, folderPerm); err != nil {
			return fmt.Errorf("creating the parent folders: %w", err)
		}
	}
	tmp, err := writeTemp(r, name, plan)
	if err != nil {
		return err
	}
	current, err := readState(r, name, plan.Expect.Size)
	if err != nil {
		return errors.Join(err, removeTemp(r, tmp))
	}
	if !current.Same(plan.Expect) {
		return errors.Join(domain.ErrFileChanged, removeTemp(r, tmp))
	}
	if err := r.Rename(tmp, name); err != nil {
		return errors.Join(fmt.Errorf("replacing the file: %w", err), removeTemp(r, tmp))
	}
	if err := syncDir(r, dir); err != nil {
		return fmt.Errorf("the file was written, but %w", err)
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
	dev, ino := identity(fi)
	state := domain.FileState{Kind: domain.FileRegular, Mode: fi.Mode(), Size: fi.Size(), Device: dev, Inode: ino}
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

func writeTemp(r *os.Root, name string, plan domain.EditPlan) (string, error) {
	var suffix [6]byte
	_, _ = rand.Read(suffix[:])
	tmp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+".zest-"+hex.EncodeToString(suffix[:])+".tmp")
	perm := fs.FileMode(newFile)
	if plan.Expect.Kind == domain.FileRegular {
		perm = plan.Expect.Mode & keptBits
	}
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, perm&fs.ModePerm)
	if err != nil {
		return "", fmt.Errorf("creating a temporary file: %w", err)
	}
	err = fill(f, plan, perm)
	if cerr := f.Close(); cerr != nil {
		err = errors.Join(err, cerr)
	}
	if err != nil {
		return "", errors.Join(fmt.Errorf("writing a temporary file: %w", err), removeTemp(r, tmp))
	}
	return tmp, nil
}

func fill(f *os.File, plan domain.EditPlan, perm fs.FileMode) error {
	if _, err := f.Write(plan.Content); err != nil {
		return err
	}
	if plan.Expect.Kind == domain.FileRegular {
		if err := f.Chmod(perm); err != nil {
			return err
		}
	}
	return f.Sync()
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
