package ignore

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"
)

const (
	gitEntry     = ".git"
	excludesFile = "info/exclude"
	maxFileBytes = 1 << 20
	maxWalked    = 100_000
	maxWalkTime  = 2 * time.Second
)

type Disk struct {
	roots    []string
	excludes string
	folders  map[string]*repository
	walked   int
	walking  time.Duration
}

type repository struct {
	top   string
	rules *Frame
}

func NewDisk(excludes string, roots ...string) *Disk {
	return &Disk{roots: roots, excludes: excludes, folders: map[string]*repository{}}
}

func UserExcludes(home, configHome string) string {
	switch {
	case filepath.IsAbs(configHome):
		return filepath.Join(configHome, "git", "ignore")
	case filepath.IsAbs(home):
		return filepath.Join(home, ".config", "git", "ignore")
	}
	return ""
}

func (d *Disk) Ignored(path string) bool {
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	folder := d.folder(filepath.Dir(path))
	return folder != nil && folder.ignores(path, info.IsDir())
}

func (d *Disk) Walk(folder string, visit func(rel string, entry fs.DirEntry, ignored func() bool) error) (whole bool) {
	started := time.Now()
	until := started.Add(maxWalkTime - d.walking)
	defer func() { d.walking += time.Since(started) }()
	info, err := os.Lstat(folder)
	if err != nil || !info.IsDir() {
		return true
	}
	return d.walk(folder, "", until, visit) != walkCut
}

type walkEnd int

const (
	walkDone walkEnd = iota
	walkStopped
	walkCut
)

func (d *Disk) walk(top, rel string, until time.Time, visit func(rel string, entry fs.DirEntry, ignored func() bool) error) walkEnd {
	folder := filepath.Join(top, filepath.FromSlash(rel))
	entries, err := entriesOf(folder, maxWalked-d.walked+1)
	switch {
	case errors.Is(err, fs.ErrPermission), errors.Is(err, fs.ErrNotExist):
		return walkDone
	case err != nil:
		return walkCut
	}
	rules := d.folder(folder)
	for _, entry := range entries {
		d.walked++
		if d.walked > maxWalked || time.Now().After(until) {
			return walkCut
		}
		inner := path.Join(rel, entry.Name())
		ignored := func() bool {
			return rules != nil && rules.ignores(filepath.Join(folder, entry.Name()), entry.IsDir())
		}
		switch err := visit(inner, entry, ignored); {
		case errors.Is(err, fs.SkipDir):
			continue
		case err != nil:
			return walkStopped
		}
		if !entry.IsDir() {
			continue
		}
		if end := d.walk(top, inner, until, visit); end != walkDone {
			return end
		}
	}
	return walkDone
}

func entriesOf(folder string, limit int) ([]fs.DirEntry, error) {
	f, err := os.Open(folder)
	if err != nil {
		return nil, err
	}
	entries, err := f.ReadDir(limit)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return cmp.Compare(a.Name(), b.Name()) })
	return entries, errors.Join(err, f.Close())
}

func (r *repository) ignores(path string, dir bool) bool {
	rel, err := filepath.Rel(r.top, path)
	return err == nil && r.rules.Ignored(filepath.ToSlash(rel), dir)
}

func (d *Disk) folder(dir string) *repository {
	if known, ok := d.folders[dir]; ok {
		return known
	}
	found := d.read(dir)
	d.folders[dir] = found
	return found
}

func (d *Disk) read(dir string) *repository {
	if _, err := os.Lstat(filepath.Join(dir, gitEntry)); err == nil {
		var rules *Frame
		for _, file := range []string{d.excludes, filepath.Join(dir, gitEntry, excludesFile), filepath.Join(dir, File)} {
			rules = rules.With(".", contents(file))
		}
		return &repository{top: dir, rules: rules}
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return nil
	}
	above := d.folder(parent)
	if above == nil {
		return nil
	}
	rel, err := filepath.Rel(above.top, dir)
	if err != nil {
		return nil
	}
	rel = filepath.ToSlash(rel)
	switch {
	case !above.ignores(dir, true):
	case slices.Contains(d.roots, dir):
		return nil
	default:
		return &repository{top: above.top, rules: above.rules.With(".", []byte("*"))}
	}
	return &repository{top: above.top, rules: above.rules.With(rel, contents(filepath.Join(dir, File)))}
}

func contents(file string) []byte {
	if file == "" {
		return nil
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes))
	if closed := f.Close(); err != nil || closed != nil {
		return nil
	}
	return data
}
