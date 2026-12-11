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

func (e *Editor) Locate(root, path string) domain.FileLocation {
	loc := domain.FileLocation{Root: root, Path: filepath.Clean(path)}
	rel, err := filepath.Rel(root, loc.Path)
	if err != nil || !filepath.IsLocal(rel) {
		return loc
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return loc
	}
	defer func() { _ = r.Close() }()
	existing := filepath.Dir(rel)
	for {
		_, err := r.Stat(existing)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) || existing == "." {
			return loc
		}
		existing = filepath.Dir(existing)
	}
	loc.Inside, loc.Rel, loc.Resolved = true, rel, rel
	if resolved, ok := resolve(root, existing, rel); ok {
		loc.Resolved = resolved
	}
	return loc
}

func resolve(root, existing, rel string) (string, bool) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	realDir, err := filepath.EvalSymlinks(filepath.Join(root, existing))
	if err != nil {
		return "", false
	}
	dirRel, err := filepath.Rel(realRoot, realDir)
	if err != nil || !filepath.IsLocal(dirRel) {
		return "", false
	}
	rest, err := filepath.Rel(existing, rel)
	if err != nil {
		return "", false
	}
	return filepath.Join(dirRel, rest), true
}

func (e *Editor) Read(loc domain.FileLocation, limit int64) (domain.FileState, error) {
	r, name, err := open(loc, false)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.FileState{Kind: domain.FileMissing}, nil
	}
	if err != nil {
		return domain.FileState{}, err
	}
	defer func() { _ = r.Close() }()
	return readState(r, name, limit)
}

func (e *Editor) Write(plan domain.EditPlan) error {
	create := plan.Expect.Kind == domain.FileMissing
	if !create && plan.Expect.Kind != domain.FileRegular {
		return errors.New("only a regular file or a new file can be written")
	}
	r, name, err := open(plan.Location, create)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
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
		_ = r.Remove(tmp)
		return err
	}
	if !current.Same(plan.Expect) {
		_ = r.Remove(tmp)
		return domain.ErrFileChanged
	}
	if err := r.Rename(tmp, name); err != nil {
		_ = r.Remove(tmp)
		return fmt.Errorf("replacing the file: %w", err)
	}
	syncDir(r, dir)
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

func readState(r *os.Root, name string, limit int64) (domain.FileState, error) {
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
	defer func() { _ = f.Close() }()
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
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = r.Remove(tmp)
		return "", fmt.Errorf("writing a temporary file: %w", err)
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

func syncDir(r *os.Root, dir string) {
	d, err := r.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
