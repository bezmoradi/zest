package browserlogin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	maxFileBytes = 1 << 20
	privateMode  = 0o600
	lockWait     = 10 * time.Second
	lockPoll     = 50 * time.Millisecond
)

type PrivateFile struct {
	path string
	name string
}

func NewPrivateFile(path, name string) *PrivateFile {
	return &PrivateFile{path: path, name: name}
}

func (f *PrivateFile) Path() string {
	return f.path
}

func (f *PrivateFile) Update(ctx context.Context, change func(data []byte, found bool) ([]byte, error)) (err error) {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return fmt.Errorf("creating the folder for %s: %w", f.name, err)
	}
	unlock, err := lock(ctx, f.path+".lock")
	if err != nil {
		return err
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()
	if err := f.removeLeftovers(); err != nil {
		return err
	}
	data, found, err := f.Read()
	if err != nil {
		return err
	}
	changed, err := change(data, found)
	if err != nil || changed == nil {
		return err
	}
	return f.write(changed)
}

func (f *PrivateFile) Read() (_ []byte, found bool, err error) {
	file, err := os.OpenFile(f.path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case errors.Is(err, syscall.ELOOP):
		return nil, false, fmt.Errorf("%s %s is a symbolic link; Zest reads only a regular file", f.name, f.path)
	case err != nil:
		return nil, false, fmt.Errorf("reading %s: %w", f.name, err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing %s: %w", f.name, cerr))
		}
	}()
	if err := f.checkPrivate(file); err != nil {
		return nil, false, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w", f.name, err)
	}
	if len(data) > maxFileBytes {
		return nil, false, fmt.Errorf("%s %s is larger than 1 MiB", f.name, f.path)
	}
	return data, true, nil
}

func (f *PrivateFile) checkPrivate(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("reading %s: %w", f.name, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s %s is not a regular file", f.name, f.path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("can't tell who owns %s %s", f.name, f.path)
	}
	if uid := os.Getuid(); int64(stat.Uid) != int64(uid) {
		return fmt.Errorf("%s %s belongs to user ID %d, not to you (user ID %d)", f.name, f.path, stat.Uid, uid)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("%s %s can be read or changed by other users (mode %04o); chmod 600 makes it private", f.name, f.path, perm)
	}
	return nil
}

func (f *PrivateFile) copyPattern() string {
	return "." + filepath.Base(f.path) + ".tmp-*"
}

func (f *PrivateFile) removeLeftovers() error {
	dir := filepath.Dir(f.path)
	names, err := fs.Glob(os.DirFS(dir), f.copyPattern())
	if err != nil {
		return fmt.Errorf("looking for leftover copies of %s: %w", f.name, err)
	}
	for _, name := range names {
		name = filepath.Join(dir, name)
		info, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("checking a leftover copy of %s: %w", f.name, err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := f.removeCopy(name); err != nil {
			return err
		}
	}
	return nil
}

func (f *PrivateFile) write(data []byte) error {
	dir := filepath.Dir(f.path)
	tmp, err := os.CreateTemp(dir, f.copyPattern())
	if err != nil {
		return fmt.Errorf("writing %s: %w", f.name, err)
	}
	name := tmp.Name()
	werr := fill(tmp, data)
	if cerr := tmp.Close(); cerr != nil {
		werr = errors.Join(werr, cerr)
	}
	if werr == nil {
		werr = os.Rename(name, f.path)
	}
	if werr != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", f.name, werr), f.removeCopy(name))
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("%s was written, but opening its folder to sync it failed: %w", f.name, err)
	}
	serr := d.Sync()
	if serr != nil {
		serr = fmt.Errorf("%s was written, but syncing its folder failed: %w", f.name, serr)
	}
	if cerr := d.Close(); cerr != nil {
		serr = errors.Join(serr, fmt.Errorf("closing the folder of %s: %w", f.name, cerr))
	}
	return serr
}

func fill(tmp *os.File, data []byte) error {
	if err := tmp.Chmod(privateMode); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	return tmp.Sync()
}

func (f *PrivateFile) removeCopy(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the unfinished copy of %s %s: %w", f.name, name, err)
	}
	return nil
}

func lock(ctx context.Context, path string) (func() error, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, privateMode)
	if err != nil {
		return nil, fmt.Errorf("opening the lock file %s: %w", path, err)
	}
	deadline := time.Now().Add(lockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() error { return closeLock(f, path) }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return nil, errors.Join(fmt.Errorf("locking %s: %w", path, err), closeLock(f, path))
		}
		if time.Now().After(deadline) {
			return nil, errors.Join(fmt.Errorf("%s is locked by another Zest and was still locked after %s", path, lockWait), closeLock(f, path))
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(fmt.Errorf("waiting for %s, which another Zest has locked: %w", path, ctx.Err()), closeLock(f, path))
		case <-time.After(lockPoll):
		}
	}
}

func closeLock(f *os.File, path string) error {
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing the lock file %s, which releases it: %w", path, err)
	}
	return nil
}
