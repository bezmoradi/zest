package shellparse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const executeAccess = 1

func pathTrap(name, pathList, root string, homeOf func(string) (string, bool)) string {
	if name == "" || strings.Contains(name, "/") {
		return ""
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return fmt.Sprintf("Zest can't check where PATH finds %s: %v", name, err)
	}
	top, err := RepositoryTop(root)
	if err != nil {
		return fmt.Sprintf("Zest can't check where PATH finds %s: %v", name, err)
	}
	topInfo, err := os.Stat(top)
	if err != nil {
		return fmt.Sprintf("Zest can't check where PATH finds %s: %v", name, err)
	}
	if pathList == "" {
		return fmt.Sprintf("PATH is empty, so bash may look for %s in the folder the command runs in", name)
	}
	for _, entry := range filepath.SplitList(pathList) {
		dir := domain.ExpandPathEntry(entry, homeOf)
		switch {
		case dir == "":
			return fmt.Sprintf("PATH has an empty entry, which means the folder the command runs in, ahead of where %s is found, so the project can supply %s", name, name)
		case !filepath.IsAbs(dir):
			return fmt.Sprintf("PATH lists the relative folder %q ahead of where %s is found, so the project can supply %s", entry, name, name)
		}
		candidate := filepath.Join(dir, name)
		if !executable(candidate) {
			continue
		}
		if under(candidate, rootInfo) {
			return fmt.Sprintf("PATH finds %s at %s, inside the project, so the project supplies it", name, candidate)
		}
		if under(candidate, topInfo) {
			return fmt.Sprintf("PATH finds %s at %s, inside the git repository that holds the project, so the project supplies it", name, candidate)
		}
		return ""
	}
	return ""
}

func UserHome(name string) (string, bool) {
	if name != "" {
		return accountHome(user.Lookup(name))
	}
	if home, ok := os.LookupEnv("HOME"); ok {
		return home, true
	}
	return accountHome(user.Current())
}

func accountHome(account *user.User, err error) (string, bool) {
	if err != nil {
		return "", false
	}
	return account.HomeDir, true
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && syscall.Access(path, executeAccess) == nil
}

func under(path string, root fs.FileInfo) bool {
	candidates := []string{path}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		candidates = append(candidates, real)
	}
	return slices.ContainsFunc(candidates, func(p string) bool { return contain.UnderByIdentity(filepath.Dir(p), root) })
}

func RepositoryTop(root string) (string, error) {
	for dir := root; ; {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("looking for the git repository that holds %s: %w", root, err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return root, nil
		}
		dir = parent
	}
}

func sharedGitFolder(top string) (string, error) {
	entry := filepath.Join(top, ".git")
	info, err := os.Stat(entry)
	if err != nil || info.IsDir() {
		return entry, err
	}
	text, err := smallFile(entry)
	if err != nil {
		return "", err
	}
	folder, ok := domain.GitDirLine(text)
	if !ok {
		return "", fmt.Errorf("%s names no git folder", entry)
	}
	folder = besideFile(top, folder)
	common, err := smallFile(filepath.Join(folder, "commondir"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return folder, nil
	case err != nil:
		return "", err
	}
	return besideFile(folder, strings.TrimSpace(common)), nil
}

func besideFile(folder, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(folder, path)
}

func smallFile(name string) (string, error) {
	info, err := os.Stat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > domain.GitFileLimit {
		return "", fmt.Errorf("%s isn't a file git writes", name)
	}
	data, err := os.ReadFile(name)
	return string(data), err
}
