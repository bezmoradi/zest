package gitconfig

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	readTimeout    = 10 * time.Second
	waitDelay      = time.Second
	maxOutputBytes = 1 << 20
	maxErrorBytes  = 512
	scopeLocal     = "local"
	scopeWorktree  = "worktree"
	gitlinkMode    = "160000 "
)

type Reader struct {
	env     func() []string
	findGit func(ctx context.Context, root string) (string, error)
}

type git struct {
	path string
	env  []string
}

var _ ports.GitConfig = (*Reader)(nil)

func New(env func() []string, findGit func(ctx context.Context, root string) (string, error)) *Reader {
	return &Reader{env: env, findGit: findGit}
}

func (r *Reader) RepositoryKeys(ctx context.Context, dir string) ([]string, error) {
	env, err := execution.HardenGit(r.env())
	if err != nil {
		return nil, err
	}
	path, err := r.findGit(ctx, dir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	return treeKeys(ctx, git{path: path, env: env}, dir, true)
}

func treeKeys(ctx context.Context, g git, dir string, top bool) ([]string, error) {
	keys, err := localKeysAt(ctx, g, dir)
	if err != nil || (top && len(keys) == 0) {
		return keys, err
	}
	worktree, err := output(ctx, g, dir, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(strings.TrimSuffix(worktree, "\x00")) != "true" {
		return keys, nil
	}
	subs, err := populatedSubmodules(ctx, g, dir)
	if err != nil {
		return nil, err
	}
	for _, sub := range subs {
		more, err := treeKeys(ctx, g, sub, false)
		if err != nil {
			return nil, fmt.Errorf("submodule %s: %w", sub, err)
		}
		keys = append(keys, more...)
	}
	return keys, nil
}

func localKeysAt(ctx context.Context, g git, dir string) ([]string, error) {
	out, err := output(ctx, g, dir, "config", "--list", "--show-scope", "--name-only", "-z")
	if err != nil {
		return nil, err
	}
	return localKeys(out)
}

func populatedSubmodules(ctx context.Context, g git, dir string) ([]string, error) {
	var subs []string
	err := stream(ctx, g, dir, func(record string) error {
		if !strings.HasPrefix(record, gitlinkMode) {
			return nil
		}
		_, path, ok := strings.Cut(record, "\t")
		if !ok || path == "" {
			return fmt.Errorf("git ls-files printed an entry without a path: %q", record)
		}
		sub := filepath.Join(dir, filepath.FromSlash(path))
		if _, err := os.Lstat(filepath.Join(sub, ".git")); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("check submodule %s: %w", path, err)
		}
		subs = append(subs, sub)
		return nil
	}, "ls-files", "--stage", "-z")
	return subs, err
}

func output(ctx context.Context, g git, dir string, args ...string) (string, error) {
	var out strings.Builder
	err := stream(ctx, g, dir, func(record string) error {
		if out.Len()+len(record) > maxOutputBytes {
			return fmt.Errorf("git %s printed more than %d KiB", args[0], maxOutputBytes/1024)
		}
		out.WriteString(record)
		out.WriteByte(0)
		return nil
	}, args...)
	if err != nil {
		return "", err
	}
	return out.String(), nil
}

func stream(ctx context.Context, g git, dir string, each func(string) error, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	what := "git " + args[0]
	cmd := exec.CommandContext(ctx, g.path, args...)
	cmd.Dir = dir
	cmd.Env = g.env
	cmd.WaitDelay = waitDelay
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{buf: &stderr, max: maxErrorBytes}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("run %s: %w", what, err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("run %s: %w", what, err)
	}
	eachErr := readRecords(stdout, each)
	if eachErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	switch {
	case eachErr != nil:
		return fmt.Errorf("read %s's output: %w", what, eachErr)
	case waitErr != nil:
		return fmt.Errorf("%s failed: %w%s", what, waitErr, firstLine(stderr.String()))
	}
	return nil
}

func readRecords(r io.Reader, each func(string) error) error {
	br := bufio.NewReader(r)
	for {
		record, err := br.ReadString(0)
		if record = strings.TrimSuffix(record, "\x00"); record != "" || err == nil {
			if eachErr := each(record); eachErr != nil {
				return eachErr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func localKeys(out string) ([]string, error) {
	fields := strings.Split(out, "\x00")
	if fields[len(fields)-1] != "" || len(fields)%2 != 1 {
		return nil, errors.New("git config's output isn't a list of scopes and keys")
	}
	var keys []string
	for i := 0; i+1 < len(fields); i += 2 {
		scope, key := fields[i], fields[i+1]
		if key == "" {
			return nil, errors.New("git config's output has an empty key")
		}
		if scope == scopeLocal || scope == scopeWorktree {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if line == "" {
		return ""
	}
	return ": " + line
}

type limitedWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
