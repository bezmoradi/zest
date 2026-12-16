package shellparse

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const executeAccess = 1

func pathTrap(name, pathList, root string) string {
	if name == "" || strings.Contains(name, "/") {
		return ""
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return fmt.Sprintf("Zest can't check where PATH finds %s: %v", name, err)
	}
	if pathList == "" {
		return fmt.Sprintf("PATH is empty, so bash may look for %s in the folder the command runs in", name)
	}
	for _, dir := range filepath.SplitList(pathList) {
		switch {
		case dir == "":
			return fmt.Sprintf("PATH has an empty entry, which means the folder the command runs in, ahead of where %s is found, so the project can supply %s", name, name)
		case !filepath.IsAbs(dir):
			return fmt.Sprintf("PATH lists the relative folder %q ahead of where %s is found, so the project can supply %s", dir, name, name)
		}
		candidate := filepath.Join(dir, name)
		if !executable(candidate) {
			continue
		}
		if under(candidate, rootInfo) {
			return fmt.Sprintf("PATH finds %s at %s, inside the project, so the project supplies it", name, candidate)
		}
		return ""
	}
	return ""
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && syscall.Access(path, executeAccess) == nil
}

func under(path string, root fs.FileInfo) bool {
	paths := []string{path}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		paths = append(paths, real)
	}
	for _, p := range paths {
		for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
			if info, err := os.Stat(dir); err == nil && os.SameFile(info, root) {
				return true
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return false
}
