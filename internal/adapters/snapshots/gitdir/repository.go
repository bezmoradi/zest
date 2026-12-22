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
)

func (r *Repo) Repository(ctx context.Context) (string, error) {
	path, err := r.findGit(r.root)
	if err != nil {
		return "", err
	}
	g := &git{path: path, root: r.root, environ: projectEnviron(r.env)}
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
