package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	appleGit         = "/usr/bin/git"
	xcodeSelect      = "/usr/bin/xcode-select"
	developerDir     = "DEVELOPER_DIR"
	xcodeSelectLimit = 5 * time.Second
)

var errNoDeveloperTools = fmt.Errorf("%w; xcode-select --install installs Apple's", gitdir.ErrNoGit)

func trustedGit(root string) (path, trap string, err error) {
	if trap := shellparse.New().Classify(permission.NewEffort(nil), permission.Script{Text: "git"}, root).PathTrap; trap != "" {
		return "", trap, nil
	}
	path, err = exec.LookPath("git")
	if err == nil && isAppleGit(path) {
		err = findDeveloperGit()
	}
	return path, "", err
}

func isAppleGit(path string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	found, err := os.Stat(path)
	if err != nil {
		return false
	}
	apple, err := os.Stat(appleGit)
	return err == nil && os.SameFile(found, apple)
}

func findDeveloperGit() error {
	ctx, cancel := context.WithTimeout(context.Background(), xcodeSelectLimit)
	defer cancel()
	ask := exec.CommandContext(ctx, xcodeSelect, "--print-path")
	ask.Env = []string{developerDir + "=" + os.Getenv(developerDir)}
	out, err := ask.Output()
	if ctx.Err() != nil {
		return fmt.Errorf("xcode-select didn't say within %s where Apple's developer tools are", xcodeSelectLimit)
	}
	if _, refused := errors.AsType[*exec.ExitError](err); refused {
		return errNoDeveloperTools
	}
	if err != nil {
		return fmt.Errorf("asking xcode-select for the git of Apple's developer tools: %w", err)
	}
	_, err = os.Stat(filepath.Join(strings.TrimSuffix(string(out), "\n"), "usr", "bin", "git"))
	if errors.Is(err, fs.ErrNotExist) {
		return errNoDeveloperTools
	}
	if err != nil {
		return fmt.Errorf("looking for the git of Apple's developer tools: %w", err)
	}
	return nil
}
