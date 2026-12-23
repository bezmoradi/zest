package ignore

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	gitEntry     = ".git"
	excludesFile = "info/exclude"
	maxFileBytes = 1 << 20
	maxWalked    = 100_000
	maxWalkTime  = 2 * time.Second

	testsPerStep = 8
	bytesPerStep = 32
	folderSteps  = 10
)

type Spend func(steps int) bool

type Finding struct {
	Ignored bool
	Unread  string
}

type Places struct {
	Excludes  string
	Roots     []string
	GitFolder func(top string) (string, error)
}

type Disk struct {
	places  Places
	folders map[string]*repository
	walked  int
	walking time.Duration
}

type repository struct {
	top    string
	rules  *Frame
	fold   bool
	unread string
}

func NewDisk(places Places) *Disk {
	return &Disk{places: places, folders: map[string]*repository{}}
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

func (d *Disk) Ignored(path string, spend Spend) Finding {
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return Finding{}
	}
	return d.folder(filepath.Dir(path), spend).finds(path, info.IsDir(), spend)
}

type Visit = func(rel string, entry fs.DirEntry, ignored func() Finding) error

func (d *Disk) Walk(folder string, spend Spend, visit Visit) (whole bool) {
	started := time.Now()
	until := started.Add(maxWalkTime - d.walking)
	defer func() { d.walking += time.Since(started) }()
	info, err := os.Lstat(folder)
	if err != nil || !info.IsDir() {
		return true
	}
	return d.walk(folder, "", until, spend, visit) != walkCut
}

type walkEnd int

const (
	walkDone walkEnd = iota
	walkStopped
	walkCut
)

func (d *Disk) walk(top, rel string, until time.Time, spend Spend, visit Visit) walkEnd {
	folder := filepath.Join(top, filepath.FromSlash(rel))
	entries, err := entriesOf(folder, maxWalked-d.walked+1)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return walkDone
	case err != nil:
		return walkCut
	}
	rules := d.folder(folder, spend)
	for _, entry := range entries {
		d.walked++
		if d.walked > maxWalked || time.Now().After(until) {
			return walkCut
		}
		inner := path.Join(rel, entry.Name())
		ignored := func() Finding { return rules.finds(filepath.Join(folder, entry.Name()), entry.IsDir(), spend) }
		switch err := visit(inner, entry, ignored); {
		case errors.Is(err, fs.SkipDir):
			continue
		case err != nil:
			return walkStopped
		}
		if !entry.IsDir() {
			continue
		}
		if end := d.walk(top, inner, until, spend, visit); end != walkDone {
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

func (r *repository) finds(path string, dir bool, spend Spend) Finding {
	if r == nil {
		return Finding{}
	}
	rel, err := filepath.Rel(r.top, path)
	if err != nil {
		return Finding{}
	}
	ignored, tests := r.rules.judge(filepath.ToSlash(rel), dir)
	spend(1 + tests/testsPerStep)
	return Finding{Ignored: ignored, Unread: r.unread}
}

func (d *Disk) folder(dir string, spend Spend) *repository {
	if known, ok := d.folders[dir]; ok {
		return known
	}
	if !spend(folderSteps) {
		return nil
	}
	found := d.read(dir, spend)
	d.folders[dir] = found
	return found
}

func (d *Disk) read(dir string, spend Spend) *repository {
	if _, err := os.Lstat(filepath.Join(dir, gitEntry)); err == nil {
		return d.readTop(dir, spend)
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return nil
	}
	above := d.folder(parent, spend)
	if above == nil {
		return nil
	}
	rel, err := filepath.Rel(above.top, dir)
	if err != nil {
		return nil
	}
	found := *above
	switch {
	case !above.finds(dir, true, spend).Ignored:
		found.add(filepath.ToSlash(rel), filepath.Join(dir, File), spend)
	case slices.Contains(d.places.Roots, dir):
		return nil
	default:
		found.rules = above.rules.With(".", []byte("*"))
	}
	return &found
}

func (d *Disk) readTop(dir string, spend Spend) *repository {
	found := &repository{top: dir, fold: foldsCase(dir)}
	if d.places.Excludes != "" {
		found.add(".", d.places.Excludes, spend)
	}
	folder, err := d.places.GitFolder(dir)
	if err != nil {
		found.unread = filepath.Join(dir, gitEntry)
	} else {
		found.add(".", filepath.Join(folder, excludesFile), spend)
	}
	found.add(".", filepath.Join(dir, File), spend)
	return found
}

func foldsCase(top string) bool {
	lower, err := os.Lstat(filepath.Join(top, gitEntry))
	if err != nil {
		return false
	}
	upper, err := os.Lstat(filepath.Join(top, strings.ToUpper(gitEntry)))
	return err == nil && os.SameFile(lower, upper)
}

func (r *repository) add(dir, file string, spend Spend) {
	data, err := contents(file)
	if err != nil || !spend(len(data)/bytesPerStep) {
		r.unread = file
		return
	}
	r.rules = r.rules.with(dir, data, r.fold)
}

func contents(file string) ([]byte, error) {
	info, err := os.Lstat(file)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if filepath.Base(file) == File {
			return nil, nil
		}
		info, err = os.Stat(file)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), err == nil && info.IsDir():
		return nil, nil
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular(), info.Size() > maxFileBytes:
		return nil, fmt.Errorf("%s isn't a file Zest reads whole", file)
	}
	return os.ReadFile(file)
}
