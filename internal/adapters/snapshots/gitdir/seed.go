package gitdir

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const rootFile = "zest-root"

func (r *Repo) seed(gitDir string) error {
	if err := os.WriteFile(filepath.Join(gitDir, rootFile), []byte(r.root), 0o600); err != nil {
		return fmt.Errorf("recording the project folder of the snapshots: %w", err)
	}
	from, err := r.latestOfRoot()
	if err != nil || from == "" {
		return err
	}
	if err := copyFile(filepath.Join(from, "index"), filepath.Join(gitDir, "index")); err != nil {
		return fmt.Errorf("copying the snapshot index of %s: %w", filepath.Base(from), err)
	}
	if err := linkObjects(filepath.Join(from, "objects"), filepath.Join(gitDir, "objects")); err != nil {
		return fmt.Errorf("sharing the snapshots of %s: %w", filepath.Base(from), err)
	}
	return nil
}

func (r *Repo) latestOfRoot() (string, error) {
	entries, err := os.ReadDir(r.store)
	if err != nil {
		return "", fmt.Errorf("reading the snapshots folder: %w", err)
	}
	var best string
	var bestAt time.Time
	for _, e := range entries {
		if !e.IsDir() || e.Name() == r.id {
			continue
		}
		dir := filepath.Join(r.store, e.Name())
		root, err := os.ReadFile(filepath.Join(dir, rootFile))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("reading the project folder of the snapshots %s: %w", e.Name(), err)
		}
		if string(root) != r.root {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, "index"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("reading the snapshot index of %s: %w", e.Name(), err)
		}
		if info.ModTime().After(bestAt) {
			best, bestAt = dir, info.ModTime()
		}
	}
	return best, nil
}

func linkObjects(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel == "info" || filepath.Dir(rel) == "info" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if err := os.Link(path, target); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		return nil
	})
}

func copyFile(from, to string) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := in.Close(); err == nil {
			err = cerr
		}
	}()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return errors.Join(err, out.Close())
	}
	return out.Close()
}
