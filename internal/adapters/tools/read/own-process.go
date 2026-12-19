package read

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/contain"
)

const (
	procFolder        = "/proc"
	ownProcessRefusal = " is in Zest's own process folder under /proc, which holds its environment, API key included"
)

func ownProcess(paths ...string) bool {
	for _, p := range paths {
		rel, ok := contain.Rel(procFolder, filepath.Clean(p))
		if !ok || rel == "." {
			continue
		}
		first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		if first == "self" || first == "thread-self" || ownThread(first) {
			return true
		}
	}
	return false
}

func ownThread(id string) bool {
	if n, err := strconv.Atoi(id); err != nil || n <= 0 || strconv.Itoa(n) != id {
		return false
	}
	if id == strconv.Itoa(os.Getpid()) {
		return true
	}
	_, err := os.Lstat(filepath.Join(procFolder, "self", "task", id))
	return err == nil
}

func ownProcessFolders() []fs.FileInfo {
	var folders []fs.FileInfo
	for _, name := range []string{"self", "thread-self"} {
		if info, err := os.Stat(filepath.Join(procFolder, name)); err == nil && info.IsDir() {
			folders = append(folders, info)
		}
	}
	return folders
}
