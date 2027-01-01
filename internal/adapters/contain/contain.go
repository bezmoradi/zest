package contain

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

const (
	maxLinks   = 40
	dataVolume = "/System/Volumes/Data"
	separator  = string(filepath.Separator)
)

func Rel(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel != "." && !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

func Within(dir, path string) bool {
	_, ok := Rel(dir, path)
	return ok
}

func Canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func UnderByIdentity(path string, dir fs.FileInfo) bool {
	_, ok := walkTo(path, sameAs(dir))
	return ok
}

func Respelled(path string, folders []string) (string, bool) {
	known := make([]fs.FileInfo, len(folders))
	for i, folder := range folders {
		if info, err := os.Stat(folder); err == nil {
			known[i] = info
		}
	}
	nearest := ""
	rest, ok := walkTo(path, func(info fs.FileInfo) bool {
		at := slices.IndexFunc(known, func(folder fs.FileInfo) bool { return folder != nil && os.SameFile(info, folder) })
		if at >= 0 {
			nearest = folders[at]
		}
		return at >= 0
	})
	if !ok {
		return "", false
	}
	return filepath.Join(nearest, rest), true
}

func RelByIdentity(root, path string) (string, bool) {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", false
	}
	rest, ok := walkTo(path, sameAs(rootInfo))
	return rest, ok && rest != "" && filepath.IsLocal(rest)
}

func sameAs(folder fs.FileInfo) func(fs.FileInfo) bool {
	return func(info fs.FileInfo) bool { return os.SameFile(info, folder) }
}

func walkTo(path string, found func(info fs.FileInfo) bool) (string, bool) {
	below, ok := "", false
	folder, rest := ".", filepath.Clean(path)
	if filepath.IsAbs(rest) {
		folder, rest = separator, strings.TrimPrefix(rest, separator)
	}
	for {
		info, err := os.Stat(folder)
		if errors.Is(err, fs.ErrNotExist) {
			return below, ok
		}
		if err == nil && found(info) {
			below, ok = rest, true
		}
		if rest == "" {
			return below, ok
		}
		var name string
		name, rest, _ = strings.Cut(rest, separator)
		folder = filepath.Join(folder, name)
	}
}

func WithinFold(dir, path string) bool {
	return Within(strings.ToLower(filepath.Clean(dir)), strings.ToLower(filepath.Clean(path)))
}

func RealPath(path string) (string, bool) {
	return NewResolver(func(path string) (Reached, bool) { return LookUp(path), true }).RealPath(path)
}

func RealOrGiven(path string) string {
	if real, ok := RealPath(path); ok {
		return real
	}
	return path
}

func Spellings(path string) []string {
	if real, ok := RealPath(path); ok && real != path {
		return []string{path, real}
	}
	return []string{path}
}

func Holds(root string, rootInfo fs.FileInfo, path string) bool {
	return Within(root, path) || UnderByIdentity(path, rootInfo)
}

func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func OwnsFolder(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int64(stat.Uid) == int64(os.Getuid())
}

func RepositoryTop(root string) (top string, found bool, err error) {
	for dir := root; ; dir = filepath.Dir(dir) {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return dir, true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false, fmt.Errorf("looking for the git repository that holds %s: %w", root, err)
		}
		if filepath.Dir(dir) == dir {
			return root, false, nil
		}
	}
}

func TooLong(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, syscall.ENAMETOOLONG)
}

func Missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

type Reached struct {
	Path    string
	Exists  bool
	Unclear error
}

type Resolver struct {
	lookUp func(path string) (at Reached, seen bool)
	known  map[string]Reached
}

func NewResolver(lookUp func(path string) (at Reached, seen bool)) *Resolver {
	return &Resolver{lookUp: lookUp, known: map[string]Reached{}}
}

func (r *Resolver) RealPath(path string) (string, bool) {
	path = filepath.Clean(path)
	if known := r.known[path]; known.Exists {
		return known.Path, true
	}
	top, at := ".", 0
	if filepath.IsAbs(path) {
		top, at = separator, 1
	}
	here, seen := r.follow(top, "", top)
	if !here.Exists || path == top {
		return here.Path, seen && here.Exists
	}
	for {
		length := strings.IndexByte(path[at:], filepath.Separator)
		if length < 0 {
			length = len(path) - at
		}
		end := at + length
		next, seen := r.follow(path[:end], here.Path, path[at:end])
		if !seen {
			return "", false
		}
		if !next.Exists {
			if next.Path != "" {
				return filepath.Join(next.Path, path[end:]), true
			}
			return filepath.Join(here.Path, path[at:]), true
		}
		if end == len(path) {
			return next.Path, true
		}
		here, at = next, end+1
	}
}

func (r *Resolver) follow(prefix, realParent, name string) (at Reached, seen bool) {
	if known, ok := r.known[prefix]; ok {
		return known, true
	}
	if at, seen = r.lookUp(filepath.Join(realParent, name)); seen {
		r.known[prefix] = at
	}
	return at, seen
}

func firmlinked(path string) string {
	if !OnDataVolume(path) {
		return path
	}
	below := path[len(dataVolume):]
	for folder := below; ; folder = filepath.Dir(folder) {
		if there, err := os.Stat(filepath.Join(dataVolume, folder)); err == nil {
			if here, err := os.Stat(folder); err == nil && os.SameFile(here, there) {
				return below
			}
			return path
		}
	}
}

func LookUp(path string) Reached {
	info, err := os.Lstat(path)
	if err != nil {
		return Reached{}
	}
	at := Reached{Path: path, Exists: true}
	if info.Mode()&fs.ModeSymlink != 0 {
		at = leadsTo(path)
	}
	at.Path = firmlinked(at.Path)
	return at
}

func OnDataVolume(path string) bool {
	return len(path) > len(dataVolume) && strings.EqualFold(path[:len(dataVolume)], dataVolume) && path[len(dataVolume)] == filepath.Separator
}

func leadsTo(link string) Reached {
	return walkLinks(filepath.Dir(link), []string{filepath.Base(link)})
}

func walkLinks(at string, left []string) Reached {
	var unclear error
	exists := true
	links := 0
	for len(left) > 0 {
		part := left[0]
		left = left[1:]
		next := filepath.Join(at, part)
		info, err := os.Lstat(next)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			if err != nil && !Missing(err) {
				unclear = err
			}
			at, exists = next, err == nil
			continue
		}
		if links++; links > maxLinks {
			return Reached{Unclear: &fs.PathError{Op: "follow", Path: next, Err: syscall.ELOOP}}
		}
		target, err := os.Readlink(next)
		if err != nil {
			return Reached{Unclear: err}
		}
		if filepath.IsAbs(target) {
			at = separator
		}
		left = append(strings.Split(target, separator), left...)
	}
	return Reached{Path: at, Exists: exists, Unclear: unclear}
}
