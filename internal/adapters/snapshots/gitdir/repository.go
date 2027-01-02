package gitdir

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

func (r *Repo) Repository(ctx context.Context) (string, error) {
	r.asking.Lock()
	defer r.asking.Unlock()
	if r.unanswered != nil {
		return "", r.unanswered
	}
	path, err := r.findGit(ctx, r.root)
	if err != nil {
		return "", err
	}
	limited, cancel := withLimit(ctx, domain.SnapshotTimeLimit)
	defer cancel()
	state, err := r.repository(limited, path)
	if err != nil && ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
		r.unanswered = fmt.Errorf("git didn't answer within %s in the project's own repository, so Zest doesn't ask it again in this session", domain.SnapshotTimeLimit)
		return "", r.unanswered
	}
	return state, err
}

func (r *Repo) repository(ctx context.Context, path string) (string, error) {
	g := &git{path: path, root: r.root, environ: projectEnviron(r.env())}
	var head, index []byte
	var headErr, indexErr error
	var wg sync.WaitGroup
	wg.Go(func() { head, headErr = g.run(ctx, nil, "rev-parse", "--verify", "--quiet", "HEAD") })
	wg.Go(func() { index, indexErr = g.run(ctx, nil, "ls-files", "--stage", "-z") })
	wg.Wait()
	if ge, ok := errors.AsType[*gitError](indexErr); ok && strings.Contains(ge.stderr, "not a git repository") {
		return "", nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](headErr); ok && exit.ExitCode() == 1 {
		headErr = nil
	}
	if err := errors.Join(headErr, indexErr); err != nil {
		return "", fmt.Errorf("reading the repository's HEAD and index: %w", err)
	}
	sum := sha256.Sum256(append(append(bytes.TrimSpace(head), 0), index...))
	return hex.EncodeToString(sum[:]), nil
}
