package jsonl

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	notesSuffix           = ".notes.md"
	builderNotesSuffix    = ".builder-notes.md"
	notesTempInfix        = ".notes-"
	builderNotesTempInfix = ".builder-notes-"
	maxNotesBytes         = 256 << 10
)

type notesFile struct {
	suffix string
	infix  string
	name   string
	limit  int64
}

var (
	mainNotes    = notesFile{suffix: notesSuffix, infix: notesTempInfix, name: "session notes", limit: maxNotesBytes}
	builderNotes = notesFile{suffix: builderNotesSuffix, infix: builderNotesTempInfix, name: "builder's notes", limit: maxNotesBytes}
)

type BuilderNotes struct {
	store *Store
}

func (s *Store) BuilderNotes() BuilderNotes {
	return BuilderNotes{store: s}
}

func (b BuilderNotes) Notes(sessionID string) (string, error) {
	return b.store.readNotes(builderNotes, sessionID)
}

func (b BuilderNotes) SetNotes(sessionID, text string) error {
	return b.store.writeNotes(builderNotes, sessionID, text)
}

func (b BuilderNotes) Copy(from, to string) error {
	text, err := b.Notes(from)
	if err != nil || text == "" {
		return err
	}
	return b.SetNotes(to, text)
}

func (s *Store) notesPath(f notesFile, sessionID string) (string, error) {
	if !domain.ValidSessionID(sessionID) {
		return "", fmt.Errorf("%q is %w", sessionID, domain.ErrInvalidID)
	}
	return filepath.Join(s.real, sessionID+f.suffix), nil
}

func (s *Store) Notes(sessionID string) (string, error) {
	return s.readNotes(mainNotes, sessionID)
}

func (s *Store) SetNotes(sessionID, text string) error {
	return s.writeNotes(mainNotes, sessionID, text)
}

func (s *Store) readNotes(nf notesFile, sessionID string) (string, error) {
	path, err := s.notesPath(nf, sessionID)
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("open the %s %s: %w", nf.name, path, err)
	}
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("check the %s %s: %w", nf.name, path, closeAfter(f, err))
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("the %s %s: %w", nf.name, path, closeAfter(f, errors.New("not a regular file")))
	}
	data, err := io.ReadAll(io.LimitReader(f, nf.limit+1))
	if err != nil {
		return "", fmt.Errorf("read the %s %s: %w", nf.name, path, closeAfter(f, err))
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close the %s %s: %w", nf.name, path, err)
	}
	if int64(len(data)) > nf.limit || !utf8.Valid(data) {
		return "", fmt.Errorf("the %s %s are over %d KiB or not UTF-8", nf.name, path, nf.limit>>10)
	}
	return string(data), nil
}

func (s *Store) writeNotes(nf notesFile, sessionID, text string) error {
	path, err := s.notesPath(nf, sessionID)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.real, "."+sessionID+nf.infix+"*")
	if err != nil {
		return fmt.Errorf("create the %s next to %s: %w", nf.name, path, err)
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
		return errors.Join(fmt.Errorf("save the %s %s: %w", nf.name, path, err), os.Remove(tmp.Name()))
	}
	if err := syncDir(s.real); err != nil {
		return fmt.Errorf("save the %s %s: %w", nf.name, path, err)
	}
	return nil
}

func (s *Store) removeNotesLeftovers(id string) error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("read the sessions folder: %w", err)
	}
	for _, entry := range entries {
		rest, ok := strings.CutPrefix(entry.Name(), "."+id+notesTempInfix)
		if !ok {
			rest, ok = strings.CutPrefix(entry.Name(), "."+id+builderNotesTempInfix)
		}
		if !ok {
			rest, ok = strings.CutPrefix(entry.Name(), "."+id+draftsFile.infix)
		}
		if !ok || rest == "" || strings.Trim(rest, "0123456789") != "" || !entry.Type().IsRegular() {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete the leftover notes copy %s of session %s: %w", entry.Name(), id, err)
		}
	}
	return nil
}
