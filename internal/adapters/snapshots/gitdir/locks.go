package gitdir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func holdFolder(gitDir string, how int) (*os.File, error) {
	folder, err := os.Open(gitDir)
	if err != nil {
		return nil, fmt.Errorf("opening the snapshot folder: %w", err)
	}
	if err := lockFile(folder, how); err != nil {
		return nil, errors.Join(err, folder.Close())
	}
	return folder, nil
}

func lockFile(file *os.File, how int) error {
	return untilAnswered(func() error { return syscall.Flock(int(file.Fd()), how) })
}

func untilAnswered(call func() error) error {
	for {
		if err := call(); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func filesIn(folder string, wanted func(name string) bool) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("listing the snapshot folder: %w", err)
	}
	var found []string
	for _, e := range entries {
		if wanted(e.Name()) {
			found = append(found, filepath.Join(folder, e.Name()))
		}
	}
	return found, nil
}

func clearStaleLocks(gitDir string) error {
	locks, err := filesIn(gitDir, func(name string) bool { return strings.HasSuffix(name, ".lock") })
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
