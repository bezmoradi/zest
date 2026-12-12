package gitconfig

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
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
)

type Reader struct {
	env []string
}

var _ ports.GitConfig = (*Reader)(nil)

func New(env []string) *Reader {
	return &Reader{env: env}
}

func (r *Reader) RepositoryKeys(ctx context.Context, dir string) ([]string, error) {
	env, err := execution.HardenGit(r.env)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "config", "--list", "--show-scope", "--name-only", "-z")
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = waitDelay
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{buf: &stderr, max: maxErrorBytes}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("run git config: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("run git config: %w", err)
	}
	out, readErr := io.ReadAll(io.LimitReader(stdout, maxOutputBytes+1))
	if len(out) > maxOutputBytes {
		cancel()
	}
	waitErr := cmd.Wait()
	switch {
	case len(out) > maxOutputBytes:
		return nil, fmt.Errorf("git config listed more than %d KiB of keys", maxOutputBytes/1024)
	case readErr != nil:
		return nil, fmt.Errorf("read git config's output: %w", readErr)
	case waitErr != nil:
		return nil, fmt.Errorf("git config failed: %w%s", waitErr, firstLine(stderr.String()))
	}
	return localKeys(string(out))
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
