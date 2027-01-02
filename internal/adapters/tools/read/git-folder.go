package read

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const gitEntry = ".git"

func ownGitFolder(top string) (string, error) {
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
	return contain.Disk{}.Follow(permission.GitPath(top, folder))
}

func sharedGitFolder(top string) (string, error) {
	folder, err := ownGitFolder(top)
	if err != nil {
		return folder, err
	}
	common, err := smallFile(filepath.Join(folder, "commondir"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return folder, nil
	case err != nil:
		return "", err
	}
	shared, ok := permission.CommonDirLine(common)
	if !ok {
		return folder, nil
	}
	return contain.Disk{}.Follow(permission.GitPath(folder, shared))
}

func smallFile(name string) (string, error) {
	info, err := os.Stat(name)
	if err != nil {
		return "", err
	}
	if err := permission.CheckGitFile(info.Mode().IsRegular(), info.Size()); err != nil {
		return "", fmt.Errorf("%s %w", name, err)
	}
	data, err := os.ReadFile(name)
	return string(data), err
}
