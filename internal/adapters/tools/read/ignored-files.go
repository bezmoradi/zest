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

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	gitEntry           = ".git"
	excludesFile       = "info/exclude"
	maxIgnoreFileBytes = 1 << 20
	maxFolderEntries   = 100_000

	testsPerStep = 8
	bytesPerStep = 32
	folderSteps  = 10
)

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

func NewIgnoredFiles(home, configHome string, roots []string) *IgnoredFiles {
	return &IgnoredFiles{userExcludes: userExcludes(home, configHome), roots: roots, folders: map[string]*repository{}, names: map[string]map[string]bool{}}
}

func userExcludes(home, configHome string) string {
	switch {
	case filepath.IsAbs(configHome):
		return filepath.Join(configHome, "git", "ignore")
	case filepath.IsAbs(home):
		return filepath.Join(home, ".config", "git", "ignore")
	}
	return ""
}

func (i *IgnoredFiles) Ignored(path string, effort *permission.Effort) permission.IgnoreFinding {
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return permission.IgnoreFinding{}
	}
	path, unread := i.asOnDisk(path, effort)
	if unread != "" {
		return permission.IgnoreFinding{Unread: unread}
	}
	return i.folder(filepath.Dir(path), effort).finds(path, info.IsDir(), effort)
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
		if entry != name && strings.EqualFold(entry, name) && !names[name] && sameFile(path, filepath.Join(folder, entry)) {
			return filepath.Join(folder, entry), ""
		}
	}
	return path, ""
}

func (i *IgnoredFiles) namesIn(folder string, effort *permission.Effort) (map[string]bool, error) {
	if known, ok := i.names[folder]; ok {
		return known, nil
	}
	names := map[string]bool{}
	if !effort.MayLook() {
		return names, nil
	}
	entries, err := entriesOf(folder, maxFolderEntries)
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

func allASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII })
}

func (i *IgnoredFiles) Walk(folder string, effort *permission.Effort, visit permission.FolderVisit) (whole bool) {
	info, err := os.Lstat(folder)
	if err != nil || !info.IsDir() {
		return true
	}
	return i.walk(folder, "", effort, visit) != walkCut
}

type walkEnd int

const (
	walkDone walkEnd = iota
	walkStopped
	walkCut
)

func (i *IgnoredFiles) walk(top, rel string, effort *permission.Effort, visit permission.FolderVisit) walkEnd {
	folder := filepath.Join(top, filepath.FromSlash(rel))
	entries, err := entriesOf(folder, maxFolderEntries-i.walked+1)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return walkDone
	case err != nil:
		return walkCut
	}
	rules := i.folder(folder, effort)
	for _, entry := range entries {
		i.walked++
		if i.walked > maxFolderEntries || !effort.MayLook() {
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
		if end := i.walk(top, inner, effort, visit); end != walkDone {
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
	if _, err := os.Lstat(filepath.Join(dir, gitEntry)); err == nil {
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
	found := &repository{top: dir, fold: foldsCase(dir)}
	if i.userExcludes != "" {
		found.add(".", i.userExcludes, effort)
	}
	folder, err := sharedGitFolder(dir)
	if err != nil {
		found.unread = filepath.Join(dir, gitEntry)
	} else {
		found.add(".", filepath.Join(folder, excludesFile), effort)
	}
	found.add(".", filepath.Join(dir, ignoreFile), effort)
	return found
}

func foldsCase(top string) bool {
	return sameFile(filepath.Join(top, gitEntry), filepath.Join(top, strings.ToUpper(gitEntry)))
}

func (r *repository) add(dir, file string, effort *permission.Effort) {
	data, err := ignoreFileText(file)
	if err != nil || !effort.Spend(len(data)/bytesPerStep) {
		r.unread = file
		return
	}
	r.rules = r.rules.with(dir, data, r.fold)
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
