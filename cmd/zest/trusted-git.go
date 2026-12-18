package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func trustedGit(root string) (path, trap string, err error) {
	top, err := repositoryTop(root)
	if err != nil {
		return "", "", err
	}
	classifier := shellparse.New()
	for _, dir := range []string{root, top} {
		if trap := classifier.Classify(permission.Script{Text: "git"}, dir).PathTrap; trap != "" {
			return "", trap, nil
		}
	}
	path, err = exec.LookPath("git")
	return path, "", err
}

func repositoryTop(root string) (string, error) {
	for dir := root; ; {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("looking for the repository that holds %s: %w", root, err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return root, nil
		}
		dir = parent
	}
}
