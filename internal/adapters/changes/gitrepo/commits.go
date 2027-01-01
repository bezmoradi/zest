package gitrepo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

var committedLine = regexp.MustCompile(`^[0-9a-f]+ ([0-9a-f]{40,64}) [^\t]*\t(?:commit(?: \([a-z-]+\))?|cherry-pick|revert): `)

type Commits struct {
	Env func() []string
	Git func(ctx context.Context, root string) (string, error)
}

var _ ports.CommitReader = Commits{}

func (c Commits) Mark(dir string) (domain.CommitMark, error) {
	log, err := headLog(dir)
	if err != nil || log == "" {
		return domain.CommitMark{}, err
	}
	info, err := os.Stat(log)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.CommitMark{Log: log}, nil
	}
	if err != nil {
		return domain.CommitMark{}, fmt.Errorf("look at git's log of commits: %w", err)
	}
	return domain.CommitMark{Log: log, Size: info.Size()}, nil
}

func (c Commits) Added(ctx context.Context, dir string, since domain.CommitMark) ([]string, error) {
	now, err := c.Mark(dir)
	if err != nil {
		return nil, err
	}
	if now.Log != since.Log {
		since = domain.CommitMark{Log: now.Log}
	}
	if now.Size == since.Size {
		return nil, nil
	}
	if now.Size < since.Size {
		return nil, fmt.Errorf("%s got shorter while the command ran", now.Log)
	}
	commits, err := committedAfter(now.Log, since.Size)
	if err != nil || len(commits) == 0 {
		return nil, err
	}
	env, err := execution.HardenGit(c.Env())
	if err != nil {
		return nil, err
	}
	path, err := c.Git(ctx, dir)
	if err != nil {
		return nil, err
	}
	g := git{path: path, dir: dir, env: append(env, "LC_ALL=C", "LANGUAGE=")}
	out, code, err := g.run(ctx, append([]string{"-c", "log.showRoot=true", "-c", "log.diffMerges=off", "log", "--no-walk", "--format=", "--name-only", "--diff-filter=A", "--no-renames", "--no-ext-diff", "--no-textconv", "-z"}, commits...)...)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, g.failed("log", code)
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}

func headLog(dir string) (string, error) {
	for at := filepath.Clean(dir); ; at = filepath.Dir(at) {
		entry := filepath.Join(at, ".git")
		info, err := os.Stat(entry)
		switch {
		case err == nil && info.IsDir():
			return filepath.Join(entry, "logs", "HEAD"), nil
		case err == nil && info.Mode().IsRegular():
			content, err := firstBytes(entry)
			if err != nil {
				return "", err
			}
			gitDir, ok := permission.GitDirLine(content)
			if !ok {
				return "", nil
			}
			return permission.GitPath(at, gitDir) + "/logs/HEAD", nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("look for the git repository: %w", err)
		}
		if filepath.Dir(at) == at {
			return "", nil
		}
	}
}

func firstBytes(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read the .git file: %w", err)
	}
	content, err := io.ReadAll(io.LimitReader(f, permission.GitFileLimit+1))
	if err := errors.Join(err, f.Close()); err != nil {
		return "", fmt.Errorf("read the .git file: %w", err)
	}
	if err := permission.CheckGitFile(true, int64(len(content))); err != nil {
		return "", fmt.Errorf("%s %w", path, err)
	}
	return string(content), nil
}

func committedAfter(log string, offset int64) ([]string, error) {
	f, err := os.Open(log)
	if err != nil {
		return nil, fmt.Errorf("read git's log of commits: %w", err)
	}
	var commits []string
	lines := bufio.NewScanner(io.NewSectionReader(f, offset, maxOutputBytes))
	lines.Buffer(nil, maxOutputBytes)
	for lines.Scan() {
		if found := committedLine.FindStringSubmatch(lines.Text()); found != nil {
			commits = append(commits, found[1])
		}
	}
	if err := errors.Join(lines.Err(), f.Close()); err != nil {
		return nil, fmt.Errorf("read git's log of commits: %w", err)
	}
	return commits, nil
}
