package read

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func sharedGitFolder(top string) (string, error) {
	entry := filepath.Join(top, gitEntry)
	info, err := os.Stat(entry)
	if err != nil || info.IsDir() {
		return entry, err
	}
	text, err := smallFile(entry)
	if err != nil {
		return "", err
	}
	folder, ok := permission.GitDirLine(text)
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
	if !info.Mode().IsRegular() || info.Size() > permission.GitFileLimit {
		return "", fmt.Errorf("%s isn't a file git writes", name)
	}
	data, err := os.ReadFile(name)
	return string(data), err
}
