package contain

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxLinks = 40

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
	_, ok := walkTo(path, dir)
	return ok
}

func RelByIdentity(root, path string) (string, bool) {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", false
	}
	rest, ok := walkTo(path, rootInfo)
	return rest, ok && rest != "" && filepath.IsLocal(rest)
}

func walkTo(path string, target fs.FileInfo) (string, bool) {
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, target) {
			return rest, true
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

func WithinFold(dir, path string) bool {
	return Within(strings.ToLower(filepath.Clean(dir)), strings.ToLower(filepath.Clean(path)))
}

func RealPath(path string) (string, bool) {
	return NewResolver().RealPath(path)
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

func IsFolder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

type reached struct {
	path   string
	exists bool
}

type Resolver struct {
	mu    sync.Mutex
	known map[string]reached
}

func NewResolver() *Resolver {
	return &Resolver{known: map[string]reached{}}
}

func (r *Resolver) RealPath(path string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	path = filepath.Clean(path)
	top, at := ".", 0
	if filepath.IsAbs(path) {
		top, at = string(filepath.Separator), 1
	}
	here := r.follow(top, "", top)
	if !here.exists || path == top {
		return here.path, here.exists
	}
	for {
		length := strings.IndexByte(path[at:], filepath.Separator)
		if length < 0 {
			length = len(path) - at
		}
		end := at + length
		next := r.follow(path[:end], here.path, path[at:end])
		if !next.exists {
			if next.path != "" {
				return filepath.Join(next.path, path[end:]), true
			}
			return filepath.Join(here.path, path[at:]), true
		}
		if end == len(path) {
			return next.path, true
		}
		here, at = next, end+1
	}
}

func (r *Resolver) follow(prefix, realParent, name string) reached {
	if at, ok := r.known[prefix]; ok {
		return at
	}
	at := lookUp(filepath.Join(realParent, name))
	r.known[prefix] = at
	return at
}

func lookUp(path string) reached {
	info, err := os.Lstat(path)
	if err != nil {
		return reached{}
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return reached{path: path, exists: true}
	}
	return leadsTo(path)
}

func leadsTo(link string) reached {
	separator := string(filepath.Separator)
	at, exists := filepath.Dir(link), true
	links := 0
	for left := []string{filepath.Base(link)}; len(left) > 0; {
		part := left[0]
		left = left[1:]
		next := filepath.Join(at, part)
		info, err := os.Lstat(next)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			at, exists = next, err == nil
			continue
		}
		if links++; links > maxLinks {
			return reached{}
		}
		target, err := os.Readlink(next)
		if err != nil {
			return reached{}
		}
		if filepath.IsAbs(target) {
			at = separator
		}
		left = append(strings.Split(target, separator), left...)
	}
	return reached{path: at, exists: exists}
}
