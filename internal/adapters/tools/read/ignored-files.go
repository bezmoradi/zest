package read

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
	"unicode"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	gitEntry           = ".git"
	maxIgnoreFileBytes = 1 << 20
	maxFolderEntries   = 100_000

	testsPerStep = 8
	bytesPerStep = 32
	folderSteps  = 10
)

var errLookEnded = errors.New("the look at the folder ended before it was read")

type IgnoredFiles struct {
	userExcludes string
	roots        []string
	folders      map[string]*repository
	names        map[string]map[string]bool
	walked       int
}

type repository struct {
	top    string
	rules  *ignoreFrame
	fold   bool
	unread string
}

func NewIgnoredFiles(userExcludes string, roots []string) *IgnoredFiles {
	return &IgnoredFiles{userExcludes: userExcludes, roots: roots, folders: map[string]*repository{}, names: map[string]map[string]bool{}}
}

func (i *IgnoredFiles) Ignored(path string, folder bool, effort *permission.Effort) permission.IgnoreFinding {
	path, unread := i.asOnDisk(path, effort)
	if unread != "" {
		return permission.IgnoreFinding{Unread: unread}
	}
	return i.folder(filepath.Dir(path), effort).finds(path, folder, effort)
}

func (i *IgnoredFiles) asOnDisk(path string, effort *permission.Effort) (onDisk, unread string) {
	folder, name := filepath.Dir(path), filepath.Base(path)
	if folder == path || allASCII(path) {
		return path, ""
	}
	folder, unread = i.asOnDisk(folder, effort)
	path = filepath.Join(folder, name)
	if unread != "" || allASCII(name) {
		return path, unread
	}
	names, err := i.namesIn(folder, effort)
	if err != nil {
		return path, folder
	}
	for entry := range names {
		other := filepath.Join(folder, entry)
		if entry != name && strings.EqualFold(entry, name) && !names[name] && sameInTime(path, other, effort) {
			return other, ""
		}
	}
	return path, ""
}

func (i *IgnoredFiles) namesIn(folder string, effort *permission.Effort) (map[string]bool, error) {
	if known, ok := i.names[folder]; ok {
		return known, nil
	}
	names := map[string]bool{}
	if !effort.MayLook(folder) {
		return nil, errLookEnded
	}
	entries, err := entriesInTime(folder, maxFolderEntries, effort)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		names[entry.Name()] = true
	}
	i.names[folder] = names
	return names, nil
}

func sameFile(a, b string) bool {
	first, err := os.Lstat(a)
	if err != nil {
		return false
	}
	second, err := os.Lstat(b)
	return err == nil && os.SameFile(first, second)
}

func sameInTime(a, b string, effort *permission.Effort) bool {
	same, _ := permission.Look(effort, a, func() bool { return sameFile(a, b) })
	return same
}

func allASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII })
}

func (i *IgnoredFiles) Walk(folder string, effort *permission.Effort, mayOpen func(folder string) bool, visit permission.FolderVisit) (whole bool) {
	return i.walk(folder, "", effort, mayOpen, visit) != walkCut
}

type walkEnd int

const (
	walkDone walkEnd = iota
	walkStopped
	walkCut
)

func (i *IgnoredFiles) walk(top, rel string, effort *permission.Effort, mayOpen func(folder string) bool, visit permission.FolderVisit) walkEnd {
	folder := filepath.Join(top, filepath.FromSlash(rel))
	if !mayOpen(folder) {
		effort.Missed(folder)
		return walkCut
	}
	entries, err := entriesInTime(folder, maxFolderEntries-i.walked+1, effort)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return walkDone
	case err != nil:
		return walkCut
	}
	rules := i.folder(folder, effort)
	for _, entry := range entries {
		i.walked++
		if i.walked > maxFolderEntries || !effort.MayLook(folder) {
			return walkCut
		}
		inner := path.Join(rel, entry.Name())
		ignored := func() permission.IgnoreFinding {
			return rules.finds(filepath.Join(folder, entry.Name()), entry.IsDir(), effort)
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
		if end := i.walk(top, inner, effort, mayOpen, visit); end != walkDone {
			return end
		}
	}
	return walkDone
}

func entriesInTime(folder string, limit int, effort *permission.Effort) ([]fs.DirEntry, error) {
	type listing struct {
		entries []fs.DirEntry
		err     error
	}
	found, seen := permission.Look(effort, folder, func() listing {
		entries, err := entriesOf(folder, limit)
		return listing{entries: entries, err: err}
	})
	if !seen {
		return nil, errLookEnded
	}
	return found.entries, found.err
}

func entriesOf(folder string, limit int) ([]fs.DirEntry, error) {
	f, err := contain.OpenFolder(folder)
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

func (r *repository) finds(path string, dir bool, effort *permission.Effort) permission.IgnoreFinding {
	if r == nil {
		return permission.IgnoreFinding{}
	}
	rel, err := filepath.Rel(r.top, path)
	if err != nil {
		return permission.IgnoreFinding{}
	}
	ignored, tests := r.rules.judge(filepath.ToSlash(rel), dir)
	effort.Spend(1 + tests/testsPerStep)
	return permission.IgnoreFinding{Ignored: ignored, Unread: r.unread}
}

func (i *IgnoredFiles) folder(dir string, effort *permission.Effort) *repository {
	if known, ok := i.folders[dir]; ok {
		return known
	}
	if !effort.Spend(folderSteps) {
		return nil
	}
	found := i.read(dir, effort)
	i.folders[dir] = found
	return found
}

func (i *IgnoredFiles) read(dir string, effort *permission.Effort) *repository {
	entry := filepath.Join(dir, gitEntry)
	if isTop, _ := permission.Look(effort, entry, func() bool { return contain.Exists(entry) }); isTop {
		return i.readTop(dir, effort)
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return nil
	}
	above := i.folder(parent, effort)
	if above == nil {
		return nil
	}
	rel, err := filepath.Rel(above.top, dir)
	if err != nil {
		return nil
	}
	found := *above
	switch {
	case !above.finds(dir, true, effort).Ignored:
		found.add(filepath.ToSlash(rel), filepath.Join(dir, ignoreFile), effort)
	case slices.Contains(i.roots, dir):
		return nil
	default:
		found.rules = above.rules.with(".", []byte("*"), false)
	}
	return &found
}

func (i *IgnoredFiles) readTop(dir string, effort *permission.Effort) *repository {
	type rules struct {
		files []string
		fold  bool
		err   error
	}
	read, seen := permission.Look(effort, dir, func() rules {
		files, err := excludeFiles(i.userExcludes, dir)
		return rules{files: files, fold: foldsCase(dir), err: err}
	})
	found := &repository{top: dir, fold: read.fold}
	if !seen || read.err != nil {
		found.unread = filepath.Join(dir, gitEntry)
	}
	for _, file := range read.files {
		found.add(".", file, effort)
	}
	found.add(".", filepath.Join(dir, ignoreFile), effort)
	return found
}

func foldsCase(top string) bool {
	return sameFile(filepath.Join(top, gitEntry), filepath.Join(top, strings.ToUpper(gitEntry)))
}

func (r *repository) add(dir, file string, effort *permission.Effort) {
	type content struct {
		data []byte
		err  error
	}
	read, seen := permission.Look(effort, file, func() content {
		data, err := ignoreFileText(file)
		return content{data: data, err: err}
	})
	if !seen || read.err != nil || !effort.Spend(len(read.data)/bytesPerStep) {
		r.unread = file
		return
	}
	r.rules = r.rules.with(dir, read.data, r.fold)
}

func ignoreFileText(file string) ([]byte, error) {
	info, err := os.Lstat(file)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if filepath.Base(file) == ignoreFile {
			return nil, nil
		}
		info, err = os.Stat(file)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), err == nil && info.IsDir():
		return nil, nil
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular(), info.Size() > maxIgnoreFileBytes:
		return nil, fmt.Errorf("%s isn't a file Zest reads whole", file)
	}
	return os.ReadFile(file)
}
