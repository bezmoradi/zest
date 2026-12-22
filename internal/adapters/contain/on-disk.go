package contain

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
	other, err := os.Lstat(filepath.Join(dir, strings.Map(otherCase, typed)))
	if err != nil || !os.SameFile(info, other) {
		return typed
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return typed
	}
	found := typed
	for _, entry := range entries {
		if entry.Name() == typed {
			return typed
		}
		if strings.EqualFold(entry.Name(), typed) {
			found = entry.Name()
		}
	}
	return found
}

func otherCase(r rune) rune {
	if unicode.IsUpper(r) {
		return unicode.ToLower(r)
	}
	return unicode.ToUpper(r)
}
