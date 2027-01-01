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
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/snapshots/gitdir"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	appleGit         = "/usr/bin/git"
	xcodeSelect      = "/usr/bin/xcode-select"
	developerDir     = "DEVELOPER_DIR"
	xcodeSelectLimit = 5 * time.Second
	xcodeSelectDrain = 100 * time.Millisecond
)

var (
	errNoDeveloperTools = conversation.OwnErrorf("%w; `xcode-select --install` installs Apple's", gitdir.ErrNoGit)

	appleTools developerTools
)

type developerTools struct {
	mu     sync.Mutex
	found  bool
	asking *developerAnswer
}

type developerAnswer struct {
	waiting int
	stop    context.CancelFunc
	given   chan struct{}
	err     error
}

func (d *developerTools) check(ctx context.Context) error {
	answer := d.ask(ctx)
	if answer == nil {
		return nil
	}
	defer d.leave(answer)
	select {
	case <-answer.given:
		return answer.err
	case <-ctx.Done():
		return stoppedAsking(ctx)
	}
}

func (d *developerTools) ask(ctx context.Context) *developerAnswer {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.found {
		return nil
	}
	if d.asking == nil {
		shared, stop := context.WithCancel(context.WithoutCancel(ctx))
		d.asking = &developerAnswer{stop: stop, given: make(chan struct{})}
		go d.answer(shared, d.asking)
	}
	d.asking.waiting++
	return d.asking
}

func (d *developerTools) answer(ctx context.Context, answer *developerAnswer) {
	answer.err = findDeveloperGit(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.found = d.found || answer.err == nil
	d.forget(answer)
	close(answer.given)
}

func (d *developerTools) leave(answer *developerAnswer) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if answer.waiting--; answer.waiting == 0 {
		answer.stop()
		d.forget(answer)
	}
}

func (d *developerTools) forget(answer *developerAnswer) {
	if d.asking == answer {
		d.asking = nil
	}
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
	ask.WaitDelay = xcodeSelectDrain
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
