package gitdir

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	keptFolder    = "kept"
	copyingFile   = "undoing-copy"
	keptFileMode  = 0o600
	keptCopyTries = 3
)

var (
	errKeepsChanging = errors.New("it changed each time Zest copied it")
	errCopyDiffers   = errors.New("the copy differs from the file")
)

type keeper struct {
	project *project
	folder  string
	copying string

	mu    sync.Mutex
	files int
}

func newKeeper(p *project, gitDir string) (*keeper, error) {
	used, err := os.ReadDir(filepath.Join(gitDir, keptFolder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("listing the files earlier undos kept: %w", err)
	}
	last := 0
	for _, e := range used {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			last = max(last, n)
		}
	}
	return &keeper{project: p, copying: filepath.Join(gitDir, copyingFile), folder: filepath.Join(gitDir, keptFolder, strconv.Itoa(last+1))}, nil
}

func (k *keeper) kept() domain.KeptFiles {
	if k.files == 0 {
		return domain.KeptFiles{}
	}
	return domain.KeptFiles{Count: k.files, Folder: k.folder}
}

func holdsContent(mode fs.FileMode) bool {
	return mode.IsRegular() || mode&fs.ModeSymlink != 0
}

func (k *keeper) keep(name string) (moved string, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for {
		info, err := k.project.root.Lstat(localPath(name))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || err == nil && !holdsContent(info.Mode()) {
			return moved, nil
		}
		if err != nil {
			return moved, keepingFailed(err)
		}
		to, err := k.place(name)
		if err != nil {
			return moved, keepingFailed(err)
		}
		err = k.project.moveOut(name, filepath.Join(k.project.dir, localPath(name)), to)
		copied := errors.Is(err, syscall.EXDEV)
		if copied {
			err = k.copyOut(name, to)
		}
		if err != nil {
			return moved, keepingFailed(err)
		}
		k.files++
		if copied {
			return "", nil
		}
		moved = to
	}
}

func keepingFailed(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	} else if linkErr, ok := errors.AsType[*os.LinkError](err); ok {
		err = linkErr.Err
	}
	return fmt.Errorf("it was left alone, since keeping a copy of it failed: %w", err)
}

func (k *keeper) giveBack(name, moved string) error {
	if moved == "" {
		return nil
	}
	if _, err := k.project.root.Lstat(localPath(name)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := os.Rename(moved, filepath.Join(k.project.dir, localPath(name))); err != nil {
		return fmt.Errorf("moving %s back from %s: %w", name, moved, err)
	}
	k.files--
	return nil
}

func (k *keeper) place(name string) (string, error) {
	first := filepath.Join(k.folder, localPath(name))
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

func (p *project) moveOut(name, from, to string) error {
	for folder := range foldersAbove(name) {
		info, err := p.root.Lstat(localPath(folder))
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s isn't a folder now", folder)
		}
	}
	return os.Rename(from, to)
}

func (k *keeper) copyOut(name, to string) error {
	for range keptCopyTries {
		before, err := k.project.root.Lstat(localPath(name))
		if err != nil {
			return err
		}
		if before.Mode()&fs.ModeSymlink != 0 {
			target, err := k.project.root.Readlink(localPath(name))
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		}
		if err := k.project.copyFile(name, k.copying, before); err != nil {
			return errors.Join(err, removeIfThere(k.copying))
		}
		after, err := k.project.root.Lstat(localPath(name))
		if err == nil && fingerprint(after) == fingerprint(before) && after.Size() == before.Size() {
			return os.Rename(k.copying, to)
		}
		if err := errors.Join(err, removeIfThere(k.copying)); err != nil {
			return err
		}
	}
	return errKeepsChanging
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (p *project) copyFile(name, to string, info fs.FileInfo) (err error) {
	from, err := p.root.OpenFile(localPath(name), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, from.Close()) }()
	if opened, err := from.Stat(); err != nil {
		return err
	} else if !os.SameFile(opened, info) {
		return errKeepsChanging
	}
	out, err := os.OpenFile(to, os.O_RDWR|os.O_CREATE|os.O_EXCL, keptFileMode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	read, written := sha256.New(), sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, read), from); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.Copy(written, out); err != nil {
		return err
	}
	if string(read.Sum(nil)) != string(written.Sum(nil)) {
		return errCopyDiffers
	}
	if err := out.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
