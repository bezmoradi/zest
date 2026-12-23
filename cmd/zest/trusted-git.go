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

var (
	errNoDeveloperTools = fmt.Errorf("%w; xcode-select --install installs Apple's", gitdir.ErrNoGit)

	appleTools = developerTools{asking: make(chan struct{}, 1)}
)

type developerTools struct {
	asking chan struct{}
	found  bool
}

func (d *developerTools) check(ctx context.Context) error {
	select {
	case d.asking <- struct{}{}:
	case <-ctx.Done():
		return stoppedAsking(ctx)
	}
	defer func() { <-d.asking }()
	if d.found {
		return nil
	}
	err := findDeveloperGit(ctx)
	d.found = err == nil
	return err
}

func stoppedAsking(ctx context.Context) error {
	return fmt.Errorf("%w: %w", gitdir.ErrGitUnknown, context.Cause(ctx))
}

func trustedGit(ctx context.Context, root string) (path, trap string, err error) {
	if trap := shellparse.New().Classify(permission.NewEffort(nil), permission.Script{Text: "git"}, root).PathTrap; trap != "" {
		return "", trap, nil
	}
	path, err = exec.LookPath("git")
	if err == nil && isAppleGit(path) {
		err = appleTools.check(ctx)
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

func findDeveloperGit(ctx context.Context) error {
	limited, cancel := context.WithTimeout(ctx, xcodeSelectLimit)
	defer cancel()
	ask := exec.CommandContext(limited, xcodeSelect, "--print-path")
	ask.Env = []string{developerDir + "=" + os.Getenv(developerDir)}
	out, err := ask.Output()
	switch {
	case ctx.Err() != nil:
		return stoppedAsking(ctx)
	case limited.Err() != nil:
		return fmt.Errorf("%w: xcode-select didn't say within %s where Apple's developer tools are", gitdir.ErrGitUnknown, xcodeSelectLimit)
	}
	if _, refused := errors.AsType[*exec.ExitError](err); refused {
		return errNoDeveloperTools
	}
	if err != nil {
		return fmt.Errorf("%w: asking xcode-select where Apple's developer tools are: %w", gitdir.ErrGitUnknown, err)
	}
	_, err = os.Stat(filepath.Join(strings.TrimSuffix(string(out), "\n"), "usr", "bin", "git"))
	if errors.Is(err, fs.ErrNotExist) {
		return errNoDeveloperTools
	}
	if err != nil {
		return fmt.Errorf("%w: looking for the git of Apple's developer tools: %w", gitdir.ErrGitUnknown, err)
	}
	return nil
}
