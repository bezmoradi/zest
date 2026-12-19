package jsonl

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

func lockSession(path, id string) (*os.File, error) {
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
