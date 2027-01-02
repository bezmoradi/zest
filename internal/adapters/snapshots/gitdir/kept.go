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
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	keptName                 = "kept"
	copySuffix               = "-copy"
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
}

type takenFile struct {
	name   string
	aside  string
	record *undoing
	folder uint64
	noted  bool
	moved  string
	copied bool
	asRead fs.FileInfo
	err    error
}

func (t *takenFile) note() error {
	if t.noted {
		return nil
	}
	if err := t.record.takes([]*takenFile{t}); err != nil {
		return err
	}
	if !t.noted {
		return fmt.Errorf("its folder %w", errFolderReplaced)
	}
	return nil
}

func (t *takenFile) settled() {
	if t.noted {
		t.noted = false
		t.record.settles(t.name)
	}
}

func newKeptFolder(gitDir string, number int) *keptFolder {
	return &keptFolder{gitDir: gitDir, path: filepath.Join(gitDir, keptName, strconv.Itoa(number))}
}

func nextKeptNumber(gitDir string, last int) (int, error) {
	all := filepath.Join(gitDir, keptName)
	info, err := os.Lstat(all)
	if errors.Is(err, fs.ErrNotExist) {
		return last + 1, nil
	}
	if err != nil {
		return 0, domain.UndoErrorf("undo keeps what it removes in %s, which Zest can't look at: %w; open its folder, then run `/undo` again", all, cause(err))
	}
	if !info.IsDir() {
		return 0, domain.UndoErrorf("undo keeps what it removes in %s, which isn't a folder now; delete or move what is there, then run `/undo` again", all)
	}
	used, err := os.ReadDir(all)
	if err != nil {
		return 0, domain.UndoErrorf("undo keeps what it removes in %s, which Zest can't read: %w; open that folder, then run `/undo` again", all, cause(err))
	}
	for _, e := range used {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			last = max(last, n)
		}
	}
	return last + 1, nil
}

func (k *keptFolder) takesFiles() bool {
	if info, err := os.Lstat(k.path); err != nil || !info.IsDir() {
		return errors.Is(err, fs.ErrNotExist)
	}
	return filepath.WalkDir(k.path, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && !allows(path, "", mayRead|mayWrite|mayEnter) {
			err = fs.ErrPermission
		}
		return err
	}) == nil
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
		return 0, fmt.Errorf("counting the files undo kept in %s: %w", k.path, cause(err))
	}
	return files, nil
}

func (k *keptFolder) kept() (domain.KeptFiles, error) {
	files, err := k.count()
	if err != nil || files == 0 {
		return domain.KeptFiles{}, err
	}
	return domain.KeptFiles{Count: files, Folder: k.path}, nil
}

func holdsContent(mode fs.FileMode) bool {
	return mode.IsRegular() || mode&fs.ModeSymlink != 0
}

func (k *keptFolder) take(p *project, t *takenFile) error {
	reached, setAside := false, false
	err := p.within(t.name, func(dir *os.Root, base string) error {
		info, err := dir.Lstat(base)
		if err != nil {
			return err
		}
		reached = true
		if info.IsDir() {
			return leftAlone(p.removeFolder(t.name))
		}
		if err := t.note(); err != nil {
			return leftAlone(err)
		}
		if err := dir.Rename(base, t.aside); err != nil {
			return leftAlone(err)
		}
		setAside = true
		if err := k.move(p, dir, t); err != nil {
			if backErr := putInto(dir, t.aside, base); backErr != nil {
				return fmt.Errorf("keeping a copy of it failed: %w; giving it its name back failed too: %w", cause(err), cause(backErr))
			}
			setAside = false
			return leftAlone(err)
		}
		setAside = t.copied
		return nil
	})
	if !setAside {
		t.settled()
	}
	switch {
	case reached:
		return err
	case errors.Is(err, fs.ErrNotExist):
		return nil
	}
	return leftAlone(err)
}

func cause(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok && pathErr.Error() == err.Error() {
		return pathErr.Err
	}
	if linkErr, ok := errors.AsType[*os.LinkError](err); ok && linkErr.Error() == err.Error() {
		return linkErr.Err
	}
	joined, ok := errors.AsType[joinedErrors](err)
	if !ok {
		return err
	}
	parts := joined.Unwrap()
	if errors.Join(parts...).Error() != err.Error() {
		return err
	}
	causes := make([]error, len(parts))
	for i, part := range parts {
		causes[i] = cause(part)
	}
	return errors.Join(causes...)
}

type joinedErrors interface {
	error
	Unwrap() []error
}

func leftAlone(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("it was left alone, since keeping a copy of it failed: %w", cause(err))
}

func (k *keptFolder) move(p *project, dir *os.Root, t *takenFile) error {
	info, err := dir.Lstat(t.aside)
	if err != nil {
		return err
	}
	if !holdsContent(info.Mode()) {
		return dir.Remove(t.aside)
	}
	t.copied = false
	err = k.moveTo(t, p.pathBeside(t.name, t.aside))
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	copied, half := k.copyOf(t), k.halfCopyOf(t)
	if t.asRead, err = copyOut(dir, t.aside, half, info); err == nil {
		err = os.Rename(half, copied)
	}
	if err == nil {
		err = k.moveTo(t, copied)
	}
	if err != nil {
		return errors.Join(err, removeIfThere(half), removeIfThere(copied))
	}
	t.copied = true
	return nil
}

func (k *keptFolder) copyOf(t *takenFile) string {
	return filepath.Join(k.path, t.aside)
}

func (k *keptFolder) halfCopyOf(t *takenFile) string {
	return k.copyOf(t) + copySuffix
}

func (k *keptFolder) hold() (*os.File, error) {
	return holdFolder(filepath.Dir(k.path), syscall.LOCK_EX)
}

func (k *keptFolder) moveTo(t *takenFile, from string) (err error) {
	if err := os.MkdirAll(filepath.Dir(k.path), privateFolder); err != nil {
		return err
	}
	held, err := k.hold()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, held.Close()) }()
	to, err := k.freePlace(t.name)
	if err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	t.moved = to
	return nil
}

func (k *keptFolder) removeEmpty() (gone bool, err error) {
	held, err := k.hold()
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, held.Close()) }()
	files, err := k.count()
	if err != nil || files > 0 {
		return false, err
	}
	var folders []string
	err = filepath.WalkDir(k.path, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			folders = append(folders, path)
		}
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("looking for the empty folders an earlier undo left: %w", cause(err))
	}
	for _, folder := range slices.Backward(folders) {
		if err := syscall.Rmdir(folder); err != nil && !isFilled(err) {
			return false, fmt.Errorf("removing the empty folder %s: %w", folder, cause(err))
		}
	}
	there, err := isAt(k.path)
	return !there, err
}

func isFilled(err error) bool {
	return errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST)
}

func numbered(path string, n int) string {
	if n == 1 {
		return path
	}
	return path + "~" + strconv.Itoa(n)
}

func (k *keptFolder) freePlace(name string) (string, error) {
	folder := k.path
	parts := strings.Split(strings.TrimSuffix(name, "/"), "/")
	for i, part := range parts {
		last := i == len(parts)-1
		for n := 1; ; n++ {
			to := numbered(filepath.Join(folder, part), n)
			info, err := os.Lstat(to)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
			if err != nil || !last && info.IsDir() {
				folder = to
				break
			}
		}
	}
	return folder, os.MkdirAll(filepath.Dir(folder), privateFolder)
}

func (k *keptFolder) holds(name string, wanted func(path string, info fs.FileInfo) (bool, error)) (bool, error) {
	return holdsBelow(k.path, strings.Split(name, "/"), wanted)
}

func holdsBelow(folder string, parts []string, wanted func(path string, info fs.FileInfo) (bool, error)) (bool, error) {
	for n := 1; ; n++ {
		at := numbered(filepath.Join(folder, parts[0]), n)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		found := false
		switch {
		case len(parts) == 1 && !info.IsDir():
			found, err = wanted(at, info)
		case len(parts) > 1 && info.IsDir():
			found, err = holdsBelow(at, parts[1:], wanted)
		}
		if found || err != nil {
			return found, err
		}
	}
}

func (k *keptFolder) flush(files []*takenFile) error {
	folders := map[string]bool{}
	for _, t := range files {
		if !t.copied {
			continue
		}
		for folder := filepath.Dir(t.moved); folder != k.gitDir && !folders[folder]; folder = filepath.Dir(folder) {
			folders[folder] = true
		}
	}
	if len(folders) == 0 {
		return nil
	}
	for folder := range maps.Keys(folders) {
		if err := withFile(folder, folderToDisk); err != nil {
			return leftAlone(err)
		}
	}
	return leftAlone(withFile(k.gitDir, (*os.File).Sync))
}

func withFile(path string, work func(*os.File) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(work(file), file.Close())
}

func handToDisk(file *os.File) error {
	return untilAnswered(func() error { return syscall.Fsync(int(file.Fd())) })
}

func folderToDisk(folder *os.File) error {
	err := handToDisk(folder)
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return err
}

func (k *keptFolder) giveBack(p *project, dir *os.Root, t *takenFile, base string) error {
	if t.moved == "" {
		return nil
	}
	if !t.copied {
		if there, err := isThere(dir, base); err != nil || there {
			return err
		}
		if err := p.stillLeadsTo(dir, t.name); err != nil {
			return fmt.Errorf("its old content stays in %s: %w", t.moved, cause(err))
		}
		if err := t.note(); err != nil {
			return fmt.Errorf("its old content stays in %s: %w", t.moved, cause(err))
		}
		if err := os.Rename(t.moved, p.pathBeside(t.name, t.aside)); err != nil {
			return fmt.Errorf("its old content stays in %s: %w", t.moved, cause(err))
		}
	}
	if err := putInto(dir, t.aside, base); errors.Is(err, fs.ErrExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("giving it its name back failed: %w", cause(err))
	}
	t.settled()
	if !t.copied {
		return nil
	}
	if err := os.Remove(t.moved); err != nil {
		return fmt.Errorf("removing the copy of %s that isn't needed: %w", t.name, cause(err))
	}
	return nil
}

func (p *project) stillLeadsTo(dir *os.Root, name string) error {
	return p.within(name, func(now *os.Root, _ string) error {
		there, err := now.Lstat(".")
		if err != nil {
			return err
		}
		opened, err := dir.Lstat(".")
		if err != nil {
			return err
		}
		if !os.SameFile(there, opened) {
			return fmt.Errorf("its folder %w", errFolderReplaced)
		}
		return nil
	})
}

func (k *keptFolder) drop(p *project, dir *os.Root, t *takenFile) error {
	if !t.copied {
		return nil
	}
	for range mostTries {
		now, err := dir.Lstat(t.aside)
		if err == nil && !unchanged(t.asRead, now) {
			if err := k.move(p, dir, t); err != nil {
				return cause(err)
			}
			if err := k.flush([]*takenFile{t}); err != nil {
				return err
			}
			continue
		}
		if err == nil {
			err = dir.Remove(t.aside)
		}
		gone := errors.Is(err, fs.ErrNotExist)
		if err != nil && !gone {
			return cause(err)
		}
		t.copied = false
		if gone {
			if same, err := isFolderOf(dir, t.folder); err != nil || !same {
				return cause(err)
			}
		}
		t.settled()
		return nil
	}
	return errKeepsChanging
}

func unchanged(before, after fs.FileInfo) bool {
	return after.Size() == before.Size() && after.ModTime().Equal(before.ModTime()) && changedAt(after) == changedAt(before)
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

func copyOut(dir *os.Root, name, to string, info fs.FileInfo) (fs.FileInfo, error) {
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := dir.Readlink(name)
		if err != nil {
			return nil, err
		}
		return info, os.Symlink(target, to)
	}
	for range mostTries {
		from, err := openToCopy(dir, name, info)
		if err != nil {
			return nil, err
		}
		before, err := from.Stat()
		if err == nil {
			err = copyFile(from, to, before)
		}
		after, statErr := from.Stat()
		if err := errors.Join(err, statErr, from.Close()); err != nil {
			return nil, err
		}
		if unchanged(before, after) {
			return after, nil
		}
		if err := os.Remove(to); err != nil {
			return nil, err
		}
	}
	return nil, errKeepsChanging
}

func sameContent(dir *os.Root, name, kept string, there, copied fs.FileInfo) (same bool, err error) {
	if there.Mode().Type() != copied.Mode().Type() || there.Size() != copied.Size() {
		return false, nil
	}
	if there.Mode()&fs.ModeSymlink != 0 {
		target, err := dir.Readlink(name)
		if err != nil {
			return false, err
		}
		keptTarget, err := os.Readlink(kept)
		return target == keptTarget, err
	}
	copyFile, err := os.Open(kept)
	if errors.Is(err, fs.ErrPermission) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, copyFile.Close()) }()
	file, err := openToCopy(dir, name, there)
	if errors.Is(err, fs.ErrPermission) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	sum, err := digest(file)
	if err != nil {
		return false, err
	}
	keptSum, err := digest(copyFile)
	return bytes.Equal(sum, keptSum), err
}

func digest(from io.Reader) ([]byte, error) {
	sum := sha256.New()
	_, err := io.Copy(sum, from)
	return sum.Sum(nil), err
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
	read := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, read), from); err != nil {
		return err
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	written, err := digest(out)
	if err != nil {
		return err
	}
	if !bytes.Equal(read.Sum(nil), written) {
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
