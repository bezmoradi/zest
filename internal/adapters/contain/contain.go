package contain

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return reached{}
	}
	return reached{path: real, exists: true}
}
