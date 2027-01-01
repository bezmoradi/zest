package jsonl

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type sideFile struct {
	suffix string
	infix  string
	name   string
	limit  int64
}

var sideFiles = []sideFile{mainNotes, builderNotes, draftsFile}

func (f sideFile) limitText() string {
	if f.limit >= 1<<20 {
		return fmt.Sprintf("%d MiB", f.limit>>20)
	}
	return fmt.Sprintf("%d KiB", f.limit>>10)
}

func (s *Store) sidePath(f sideFile, sessionID string) (string, error) {
	if !domain.ValidSessionID(sessionID) {
		return "", fmt.Errorf("%q is %w", sessionID, domain.ErrInvalidID)
	}
	return filepath.Join(s.real, sessionID+f.suffix), nil
}

func (s *Store) readSideFile(f sideFile, sessionID string) (string, bool, error) {
	path, err := s.sidePath(f, sessionID)
	if err != nil {
		return "", false, err
	}
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("open the %s %s: %w", f.name, path, err)
	}
	info, err := file.Stat()
	if err != nil {
		return "", false, fmt.Errorf("check the %s %s: %w", f.name, path, closeAfter(file, err))
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("the %s %s: %w", f.name, path, closeAfter(file, errors.New("not a regular file")))
	}
	data, err := io.ReadAll(io.LimitReader(file, f.limit+1))
	if err != nil {
		return "", false, fmt.Errorf("read the %s %s: %w", f.name, path, closeAfter(file, err))
	}
	if err := file.Close(); err != nil {
		return "", false, fmt.Errorf("close the %s %s: %w", f.name, path, err)
	}
	if int64(len(data)) > f.limit || !utf8.Valid(data) {
		return "", false, fmt.Errorf("the %s %s: over %s, or not UTF-8", f.name, path, f.limitText())
	}
	return string(data), true, nil
}

func (s *Store) writeSideFile(f sideFile, sessionID, text string) error {
	path, err := s.sidePath(f, sessionID)
	if err != nil {
		return err
	}
	return replaceFile(f.name, filepath.Join(s.real, "."+sessionID+f.infix+"*"), path, text)
}

func replaceFile(name, pattern, path, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(pattern), filepath.Base(pattern))
	if err != nil {
		return fmt.Errorf("create the %s for %s: %w", name, path, err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		return errors.Join(fmt.Errorf("make %s private: %w", tmp.Name(), closeAfter(tmp, err)), os.Remove(tmp.Name()))
	}
	if _, err := io.WriteString(tmp, text); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", tmp.Name(), closeAfter(tmp, err)), os.Remove(tmp.Name()))
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(fmt.Errorf("sync %s: %w", tmp.Name(), closeAfter(tmp, err)), os.Remove(tmp.Name()))
	}
	if err := tmp.Close(); err != nil {
		return errors.Join(fmt.Errorf("close %s: %w", tmp.Name(), err), os.Remove(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("save the %s %s: %w", name, path, err), os.Remove(tmp.Name()))
	}
	if err := syncDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("save the %s %s: %w", name, path, err)
	}
	return nil
}

func (s *Store) removeSideFile(f sideFile, sessionID string) error {
	path, err := s.sidePath(f, sessionID)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete the %s of session %s: %w", f.name, sessionID, err)
	}
	return nil
}

func (s *Store) removeSideLeftovers(id string) error {
	leftovers, err := s.sideLeftovers(id)
	if err != nil {
		return err
	}
	for _, path := range leftovers {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete the unfinished copy %s of session %s: %w", filepath.Base(path), id, err)
		}
	}
	return nil
}

func (s *Store) sideLeftovers(id string) ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read the sessions folder: %w", err)
	}
	var paths []string
	for _, entry := range entries {
		if unfinishedSideFile(entry.Name(), id) && entry.Type().IsRegular() {
			paths = append(paths, filepath.Join(s.dir, entry.Name()))
		}
	}
	return paths, nil
}

func unfinishedSideFile(name, id string) bool {
	return slices.ContainsFunc(sideFiles, func(f sideFile) bool {
		digits, ok := strings.CutPrefix(name, "."+id+f.infix)
		return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
	})
}
