package jsonl

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"golang.org/x/sys/unix"
)

const (
	notesSuffix   = ".notes.md"
	maxNotesBytes = 256 << 10
)

func (s *Store) notesPath(sessionID string) (string, error) {
	if !domain.ValidSessionID(sessionID) {
		return "", fmt.Errorf("%q is %w", sessionID, domain.ErrInvalidID)
	}
	return filepath.Join(s.real, sessionID+notesSuffix), nil
}

func (s *Store) Notes(sessionID string) (string, error) {
	path, err := s.notesPath(sessionID)
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("open the session notes %s: %w", path, err)
	}
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("check the session notes %s: %w", path, closeAfter(f, err))
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("the session notes %s: %w", path, closeAfter(f, errors.New("not a regular file")))
	}
	data, err := io.ReadAll(io.LimitReader(f, maxNotesBytes+1))
	if err != nil {
		return "", fmt.Errorf("read the session notes %s: %w", path, closeAfter(f, err))
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close the session notes %s: %w", path, err)
	}
	if len(data) > maxNotesBytes || !utf8.Valid(data) {
		return "", fmt.Errorf("the session notes %s are over %d KiB or not UTF-8", path, maxNotesBytes>>10)
	}
	return string(data), nil
}

func (s *Store) SetNotes(sessionID, text string) error {
	path, err := s.notesPath(sessionID)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.real, "."+sessionID+".notes-*")
	if err != nil {
		return fmt.Errorf("create the session notes next to %s: %w", path, err)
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
		return errors.Join(fmt.Errorf("save the session notes %s: %w", path, err), os.Remove(tmp.Name()))
	}
	return nil
}
