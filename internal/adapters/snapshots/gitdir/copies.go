package gitdir

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	absentSum   = "absent"
	newFileMode = 0o644
)

func (r *Repo) local(path string) (string, bool) {
	rel, err := filepath.Rel(r.root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

func (r *Repo) withRoot(do func(root *os.Root) error) (err error) {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return fmt.Errorf("opening the project folder: %w", err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the project folder: %w", cerr))
		}
	}()
	return do(root)
}

func (r *Repo) Keep(path string) (*domain.FileCopy, error) {
	rel, ok := r.local(path)
	if !ok {
		return nil, nil
	}
	var kept *domain.FileCopy
	err := r.withRoot(func(root *os.Root) error {
		f, err := root.Open(rel)
		if errors.Is(err, fs.ErrNotExist) {
			kept = &domain.FileCopy{Path: path, Absent: true}
			return nil
		}
		if err != nil {
			return err
		}
		content, err := io.ReadAll(io.LimitReader(f, domain.MaxFileCopy+1))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil || len(content) > domain.MaxFileCopy {
			return err
		}
		kept = &domain.FileCopy{Path: path, Content: content}
		return nil
	})
	return kept, err
}

func (r *Repo) Sum(path string) (string, error) {
	rel, ok := r.local(path)
	if !ok {
		return "", fmt.Errorf("%s is outside the project", path)
	}
	var sum string
	err := r.withRoot(func(root *os.Root) error {
		content, err := root.ReadFile(rel)
		if errors.Is(err, fs.ErrNotExist) {
			sum = absentSum
			return nil
		}
		if err != nil {
			return err
		}
		h := sha256.Sum256(content)
		sum = hex.EncodeToString(h[:])
		return nil
	})
	return sum, err
}

func (r *Repo) planCopy(target domain.Undoable) (domain.UndoPlan, error) {
	p := domain.UndoPlan{Target: target}
	rel, ok := r.local(target.Previous.Path)
	if !ok {
		return p, fmt.Errorf("%s is outside the project", target.Previous.Path)
	}
	now, err := r.Sum(target.Previous.Path)
	if err != nil {
		return p, err
	}
	name := filepath.ToSlash(rel)
	switch {
	case now != target.Left:
		p.Conflicts = []string{name}
	case target.Previous.Absent:
		p.Remove = []string{name}
	case now == absentSum:
		p.BringBack = []string{name}
	default:
		p.Restore = []string{name}
	}
	return p, nil
}

func (r *Repo) undoCopy(shown domain.UndoPlan, overwrite bool) (domain.UndoRecord, error) {
	p, err := r.planCopy(shown.Target)
	if err != nil {
		return domain.UndoRecord{}, err
	}
	if !samePlan(p, shown) {
		return domain.UndoRecord{}, ErrPlanChanged
	}
	rec := domain.UndoRecord{ID: p.Target.ID, Restored: p.Restore, Removed: p.Remove, BroughtBack: p.BringBack}
	if len(p.Conflicts) > 0 && !overwrite {
		rec.Left = p.Conflicts
		return rec, nil
	}
	prev := p.Target.Previous
	rel, _ := r.local(prev.Path)
	name := filepath.ToSlash(rel)
	if len(p.Conflicts) > 0 {
		if prev.Absent {
			rec.Removed = []string{name}
		} else {
			rec.Restored = []string{name}
		}
	}
	err = r.withRoot(func(root *os.Root) error {
		if prev.Absent {
			if err := root.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("removing %s: %w", name, err)
			}
			return nil
		}
		mode := fs.FileMode(newFileMode)
		info, err := root.Stat(rel)
		switch {
		case err == nil:
			mode = info.Mode().Perm()
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("reading %s: %w", name, err)
		}
		if err := root.WriteFile(rel, prev.Content, mode); err != nil {
			return fmt.Errorf("writing %s back: %w", name, err)
		}
		return nil
	})
	if err != nil {
		return domain.UndoRecord{}, err
	}
	want := absentSum
	if !prev.Absent {
		h := sha256.Sum256(prev.Content)
		want = hex.EncodeToString(h[:])
	}
	got, err := r.Sum(prev.Path)
	if err != nil {
		return domain.UndoRecord{}, fmt.Errorf("checking %s after the undo: %w", name, err)
	}
	if got != want {
		rec.Failed = []string{name}
	}
	return rec, nil
}
