package contain

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
	rest := ""
	for current := filepath.Clean(path); ; {
		if real, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(real, rest), true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
}
