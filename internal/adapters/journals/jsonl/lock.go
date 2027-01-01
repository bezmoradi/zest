package jsonl

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	newLockWait  = 2 * time.Second
	newLockPause = 5 * time.Millisecond
)

func lockNewSession(path, id string) (*os.File, error) {
	for end := time.Now().Add(newLockWait); ; time.Sleep(newLockPause) {
		f, err := lockSession(path, id)
		if !errors.Is(err, domain.ErrLocked) || time.Now().After(end) {
			return f, err
		}
	}
}

func lockSession(path, id string) (*os.File, error) {
	for {
		f, err := lockFile(path, id)
		if err != nil {
			return nil, err
		}
		current, err := stillAt(path, f)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("check the lock file of session %s: %w", id, err), unlock(f, id))
		}
		if current {
			return f, nil
		}
		if err := unlock(f, id); err != nil {
			return nil, err
		}
	}
}

func stillAt(path string, f *os.File) (bool, error) {
	held, err := f.Stat()
	if err != nil {
		return false, err
	}
	now, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && os.SameFile(held, now), err
}

func lockFile(path, id string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the lock file of session %s: %w", id, err)
	}
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if errors.Is(err, unix.EWOULDBLOCK) {
		return nil, errors.Join(fmt.Errorf("session %s is %w (its lock is held)", id, domain.ErrLocked), closeLock(f, id))
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("lock session %s: %w", id, err), closeLock(f, id))
	}
	if err := f.Chmod(0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("make the lock file of session %s private: %w", id, err), unlock(f, id))
	}
	return f, nil
}

func unlock(f *os.File, id string) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_UN)
	if err != nil {
		err = fmt.Errorf("unlock session %s: %w", id, err)
	}
	return errors.Join(err, closeLock(f, id))
}

func removeLock(path, id string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete the lock file of session %s: %w", id, err)
	}
	return nil
}

func closeLock(f *os.File, id string) error {
	if err := f.Close(); err != nil {
		return fmt.Errorf("close the lock file of session %s: %w", id, err)
	}
	return nil
}
