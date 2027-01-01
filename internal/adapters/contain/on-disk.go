package contain

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
)

func RealPathOnDisk(path string) (string, bool) {
	real, ok := RealPath(path)
	if !ok || !followed(real) {
		return "", false
	}
	return inDiskCase(real), true
}

func followed(real string) bool {
	for {
		info, err := os.Lstat(real)
		if err == nil {
			return info.Mode()&fs.ModeSymlink == 0
		}
		parent := filepath.Dir(real)
		if parent == real || !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return false
		}
		real = parent
	}
}

func inDiskCase(path string) string {
	separator := string(filepath.Separator)
	at := separator
	parts := strings.Split(strings.TrimPrefix(path, separator), separator)
	for i, part := range parts {
		info, err := os.Lstat(filepath.Join(at, part))
		if err != nil {
			return filepath.Join(append([]string{at}, parts[i:]...)...)
		}
		at = filepath.Join(at, nameOnDisk(at, part, info))
	}
	return at
}

func nameOnDisk(dir, typed string, info fs.FileInfo) string {
	if other, err := os.Lstat(filepath.Join(dir, strings.Map(otherCase, typed))); plainASCII(typed) && (err != nil || !os.SameFile(info, other)) {
		return typed
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return typed
	}
	if slices.ContainsFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == typed }) {
		return typed
	}
	for _, entry := range entries {
		if !strings.EqualFold(entry.Name(), typed) && plainASCII(entry.Name()) && plainASCII(typed) {
			continue
		}
		if there, err := entry.Info(); err == nil && os.SameFile(info, there) {
			return entry.Name()
		}
	}
	return typed
}

func plainASCII(name string) bool {
	return !strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII })
}

func otherCase(r rune) rune {
	if unicode.IsUpper(r) {
		return unicode.ToLower(r)
	}
	return unicode.ToUpper(r)
}
