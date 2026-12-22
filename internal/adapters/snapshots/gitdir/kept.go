package gitdir

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	keptName                 = "kept"
	keptFileMode             = 0o600
	ownerRead    fs.FileMode = 0o400
	mostTries                = 3
)

var (
	errKeepsChanging = errors.New("it changed each time Zest copied it")
	errCopyDiffers   = errors.New("the copy differs from the file")
	errComesBack     = errors.New("another program wrote it again each time Zest moved it out")
)

type keptFolder struct {
	gitDir string
	path   string

	mu    sync.Mutex
	files int
}

type takenFile struct {
	name   string
	aside  string
	moved  string
	copied bool
}

func newKeptFolder(gitDir string, number int) *keptFolder {
	return &keptFolder{gitDir: gitDir, path: filepath.Join(gitDir, keptName, strconv.Itoa(number))}
}

func nextKeptNumber(gitDir string) (int, error) {
	all := filepath.Join(gitDir, keptName)
	info, err := os.Lstat(all)
	if errors.Is(err, fs.ErrNotExist) {
		return 1, nil
	}
	if err != nil {
		return 0, fmt.Errorf("looking at the folder for the files undo keeps: %w", err)
	}
	if !info.IsDir() {
		return 0, fmt.Errorf("undo keeps what it removes in %s, which isn't a folder now; delete or move what is there, then run /undo again", all)
	}
	used, err := os.ReadDir(all)
	if err != nil {
		return 0, fmt.Errorf("listing the files earlier undos kept: %w", err)
	}
	last := 0
	for _, e := range used {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			last = max(last, n)
		}
	}
	return last + 1, nil
}

func (k *keptFolder) count() (int, error) {
	files := 0
	err := filepath.WalkDir(k.path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files++
		}
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("counting the files an earlier undo kept: %w", err)
	}
	return files, nil
}

func (k *keptFolder) kept() domain.KeptFiles {
	if k.files == 0 {
		return domain.KeptFiles{}
	}
	return domain.KeptFiles{Count: k.files, Folder: k.path}
}

func holdsContent(mode fs.FileMode) bool {
	return mode.IsRegular() || mode&fs.ModeSymlink != 0
}

func (k *keptFolder) take(p *project, t *takenFile) error {
	reached := false
	err := p.within(t.name, func(dir *os.Root, base string) error {
		info, err := dir.Lstat(base)
		if err != nil {
			return err
		}
		reached = true
		if info.IsDir() {
			return keepingFailed(dir.Remove(base))
		}
		if err := dir.Rename(base, t.aside); err != nil {
			return keepingFailed(err)
		}
		if err := k.move(p, dir, t); err != nil {
			return errors.Join(keepingFailed(err), putInto(dir, t.aside, base))
		}
		return nil
	})
	switch {
	case reached:
		return err
	case errors.Is(err, fs.ErrNotExist):
		return nil
	}
	return keepingFailed(err)
}

func keepingFailed(err error) error {
	if err == nil {
		return nil
	}
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	} else if linkErr, ok := errors.AsType[*os.LinkError](err); ok {
		err = linkErr.Err
	}
	return fmt.Errorf("it was left alone, since keeping a copy of it failed: %w", err)
}

func (k *keptFolder) move(p *project, dir *os.Root, t *takenFile) error {
	info, err := dir.Lstat(t.aside)
	if err != nil {
		return err
	}
	if !holdsContent(info.Mode()) {
		return dir.Remove(t.aside)
	}
	err = k.moveTo(t, p.pathBeside(t.name, t.aside))
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if err := copyOut(dir, t.aside, k.copyOf(t), info); err != nil {
		return errors.Join(err, removeIfThere(k.copyOf(t)))
	}
	t.copied = true
	return nil
}

func (k *keptFolder) copyOf(t *takenFile) string {
	return filepath.Join(k.path, localPath(path.Dir(t.name)), t.aside)
}

func (k *keptFolder) placeCopies(files []*takenFile) error {
	for _, t := range files {
		if !t.copied {
			continue
		}
		if err := k.moveTo(t, k.copyOf(t)); err != nil {
			return keepingFailed(err)
		}
	}
	return nil
}

func (k *keptFolder) moveTo(t *takenFile, from string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	to, err := k.freePlace(t.name)
	if err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	t.moved = to
	k.files++
	return nil
}

func (k *keptFolder) freePlace(name string) (string, error) {
	first := filepath.Join(k.path, localPath(name))
	if err := os.MkdirAll(filepath.Dir(first), privateFolder); err != nil {
		return "", err
	}
	to := first
	for n := 2; ; n++ {
		_, err := os.Lstat(to)
		if errors.Is(err, fs.ErrNotExist) {
			return to, nil
		}
		if err != nil {
			return "", err
		}
		to = first + "~" + strconv.Itoa(n)
	}
}

func (k *keptFolder) flush(files []*takenFile) error {
	folders := map[string]bool{}
	for _, t := range files {
		if !t.copied {
			continue
		}
		for folder := filepath.Dir(k.copyOf(t)); folder != k.gitDir && !folders[folder]; folder = filepath.Dir(folder) {
			folders[folder] = true
		}
	}
	if len(folders) == 0 {
		return nil
	}
	for folder := range maps.Keys(folders) {
		if err := withFile(folder, handToDisk); err != nil {
			return keepingFailed(err)
		}
	}
	if err := withFile(k.gitDir, (*os.File).Sync); err != nil {
		return keepingFailed(err)
	}
	return nil
}

func withFile(path string, work func(*os.File) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(work(file), file.Close())
}

func handToDisk(file *os.File) error {
	for {
		if err := syscall.Fsync(int(file.Fd())); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func (k *keptFolder) giveBack(p *project, dir *os.Root, t *takenFile, base string) error {
	if t.copied {
		return k.dropCopy(dir, t, base)
	}
	if t.moved == "" {
		return nil
	}
	if there, err := isThere(dir, base); err != nil || there {
		return err
	}
	if err := os.Rename(t.moved, p.pathBeside(t.name, t.aside)); err != nil {
		return fmt.Errorf("moving %s back from %s: %w", t.name, t.moved, err)
	}
	k.countOut()
	return putInto(dir, t.aside, base)
}

func (k *keptFolder) dropCopy(dir *os.Root, t *takenFile, base string) error {
	if err := putInto(dir, t.aside, base); err != nil {
		return err
	}
	if t.moved == "" {
		return removeIfThere(k.copyOf(t))
	}
	if err := os.Remove(t.moved); err != nil {
		return fmt.Errorf("removing the copy of %s that isn't needed: %w", t.name, err)
	}
	k.countOut()
	return nil
}

func (k *keptFolder) countOut() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.files--
}

func (t *takenFile) drop(dir *os.Root) error {
	if !t.copied {
		return nil
	}
	t.copied = false
	if err := dir.Remove(t.aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func putInto(dir *os.Root, from, to string) error {
	err := dir.Link(from, to)
	if err == nil {
		return dir.Remove(from)
	}
	if !slices.ContainsFunc([]error{syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.EPERM, syscall.ENOSYS}, func(no error) bool { return errors.Is(err, no) }) {
		return err
	}
	if there, err := isThere(dir, to); err != nil || there {
		return errors.Join(err, &fs.PathError{Op: "rename", Path: to, Err: fs.ErrExist})
	}
	return dir.Rename(from, to)
}

func copyOut(dir *os.Root, name, to string, info fs.FileInfo) error {
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := dir.Readlink(name)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	}
	for range mostTries {
		from, err := openToCopy(dir, name, info)
		if err != nil {
			return err
		}
		before, err := from.Stat()
		if err == nil {
			err = copyFile(from, to, before)
		}
		after, statErr := from.Stat()
		if err := errors.Join(err, statErr, from.Close()); err != nil {
			return err
		}
		if fingerprint(after) == fingerprint(before) && after.Size() == before.Size() {
			return nil
		}
		if err := os.Remove(to); err != nil {
			return err
		}
	}
	return errKeepsChanging
}

func openToCopy(dir *os.Root, name string, info fs.FileInfo) (*os.File, error) {
	open := func() (*os.File, error) { return dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0) }
	file, err := open()
	if !errors.Is(err, fs.ErrPermission) {
		return file, err
	}
	if err := dir.Chmod(name, info.Mode()&keptModeBits|ownerRead); err != nil {
		return nil, err
	}
	file, err = open()
	if chmodErr := dir.Chmod(name, info.Mode()&keptModeBits); chmodErr != nil && err == nil {
		return nil, errors.Join(chmodErr, file.Close())
	}
	return file, err
}

func copyFile(from *os.File, to string, info fs.FileInfo) (err error) {
	out, err := os.OpenFile(to, os.O_RDWR|os.O_CREATE|os.O_EXCL, keptFileMode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	read, written := sha256.New(), sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, read), from); err != nil {
		return err
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.Copy(written, out); err != nil {
		return err
	}
	if !bytes.Equal(read.Sum(nil), written.Sum(nil)) {
		return errCopyDiffers
	}
	if err := out.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Chtimes(to, info.ModTime(), info.ModTime()); err != nil {
		return err
	}
	return handToDisk(out)
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !isGone(err) {
		return err
	}
	return nil
}
