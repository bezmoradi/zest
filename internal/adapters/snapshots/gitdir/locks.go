package gitdir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

func holdFolder(gitDir string, how int) (*os.File, error) {
	folder, err := os.Open(gitDir)
	if err != nil {
		return nil, fmt.Errorf("opening the snapshot folder: %w", err)
	}
	for {
		err = syscall.Flock(int(folder.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return nil, errors.Join(err, folder.Close())
	}
	return folder, nil
}

func clearStaleLocks(gitDir string) error {
	locks, err := filepath.Glob(filepath.Join(gitDir, "*.lock"))
	if err != nil || len(locks) == 0 {
		return err
	}
	alone, err := holdFolder(gitDir, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, lock := range locks {
		if err := os.Remove(lock); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing a lock a stopped git left in the snapshot folder: %w", err))
		}
	}
	return errors.Join(append(errs, removePartialPacks(gitDir), alone.Close())...)
}
