package gitdir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	quotedPrefix   = "error: '"
	noCommitSuffix = "/' does not have a commit checked out"
	invalidPrefix  = "error: invalid path '"
	notAddedPrefix = "error: unable to add '"
	notAddedSuffix = "' to index"
	otherHashLine  = "error: cannot add a submodule of a different hash algorithm"
	noIndexPrefix  = "error: unable to index file '"
	folderSuffix   = "/'"
	fatalPrefix    = "fatal: "
	warningPrefix  = "warning: "
	deniedSuffix   = ": Permission denied"
	goneSuffix     = ": No such file or directory"
	statPrefix     = "fatal: unable to stat '"
	openPrefix     = "error: open(\""
	shorterPrefix  = "fatal: failed to read "
	loopSuffix     = ": Too many levels of symbolic links"
	muslLoopSuffix = ": Symbolic link loop"
	rereadTimeout  = 2 * time.Second
	rereadWait     = 100 * time.Millisecond
	spareTries     = 2
	waitDelay      = time.Second
	emptyTree      = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	outputLimit    = 4096
)

var (
	ErrNoGit      = errors.New("git isn't installed")
	ErrGitUnknown = errors.New("it isn't known which git to run")
	errRootGone   = errors.New("the project folder wasn't there")
)

var fixedSettings = []string{
	"core.hooksPath=/dev/null",
	"core.fsmonitor=false",
	"core.autocrlf=false",
	"core.safecrlf=false",
	"core.symlinks=true",
	"core.filemode=true",
	"core.trustctime=true",
	"core.checkStat=default",
	"core.attributesFile=/dev/null",
	"core.excludesFile=/dev/null",
	"core.quotePath=false",
	"gc.auto=0",
	"init.defaultBranch=snapshots",
	"core.sharedRepository=0600",
}

type git struct {
	path    string
	gitDir  string
	root    string
	environ []string

	foldsCase   bool
	caseSetting []string
}

func withLimit(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, &domain.TookTooLongError{Limit: limit})
}

func onlyTooLong(err error) error {
	if slow, ok := errors.AsType[*domain.TookTooLongError](err); ok {
		return slow
	}
	return err
}

func hasTimeFor(ctx context.Context, work time.Duration) bool {
	end, limited := ctx.Deadline()
	return !limited || time.Until(end) > work
}

func pause(ctx context.Context, wait time.Duration) {
	select {
	case <-time.After(wait):
	case <-ctx.Done():
	}
}

func newGit(path, gitDir, root string, inherited []string) *git {
	return &git{path: path, gitDir: gitDir, root: root, environ: environ(inherited, gitDir, root)}
}

func environ(inherited []string, gitDir, root string) []string {
	out := make([]string, 0, len(inherited)+8)
	for _, kv := range inherited {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_DIR="+gitDir,
		"GIT_WORK_TREE="+root,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_COUNT=0",
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_ATTR_SOURCE="+emptyTree,
		"GIT_LITERAL_PATHSPECS=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_ALLOW_PROTOCOL=",
		"LC_ALL=C",
		"LANGUAGE=",
	)
}

func projectEnviron(inherited []string) []string {
	return slices.DeleteFunc(environ(inherited, "", ""), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_DIR=") || strings.HasPrefix(kv, "GIT_WORK_TREE=")
	})
}

func (g *git) run(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	out, _, err := g.output(ctx, stdin, args...)
	return out, err
}

func (g *git) command(ctx context.Context, args ...string) *exec.Cmd {
	full := make([]string, 0, 2*len(fixedSettings)+len(g.caseSetting)+len(args))
	for _, s := range fixedSettings {
		full = append(full, "-c", s)
	}
	full = append(full, g.caseSetting...)
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, g.path, full...)
	cmd.Dir = g.root
	cmd.Env = g.environ
	cmd.WaitDelay = waitDelay
	return cmd
}

func (g *git) output(ctx context.Context, stdin []byte, args ...string) (out []byte, messages string, err error) {
	var stdout bytes.Buffer
	if messages, err = g.write(ctx, stdin, &stdout, args...); err != nil {
		return nil, messages, err
	}
	return stdout.Bytes(), messages, nil
}

func (g *git) runUpTo(ctx context.Context, limit int, args ...string) (out []byte, cut bool, err error) {
	kept := limitedBuffer{limit: limit}
	if _, err := g.write(ctx, nil, &kept, args...); err != nil && !kept.full {
		return nil, false, err
	}
	return kept.out, kept.full, nil
}

var errFull = errors.New("the output is longer than what is kept of it")

type limitedBuffer struct {
	out   []byte
	limit int
	full  bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	room := b.limit - len(b.out)
	if len(p) <= room {
		b.out = append(b.out, p...)
		return len(p), nil
	}
	b.out, b.full = append(b.out, p[:room]...), true
	return room, errFull
}

func (g *git) write(ctx context.Context, stdin []byte, stdout io.Writer, args ...string) (messages string, err error) {
	cmd := g.command(ctx, args...)
	if g.gitDir != "" {
		held, err := holdFolder(g.gitDir, syscall.LOCK_SH)
		if err != nil {
			return "", err
		}
		defer func() { err = errors.Join(err, held.Close()) }()
		cmd.ExtraFiles = []*os.File{held}
	}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("git %s stopped: %w", subcommand(args), context.Cause(ctx))
		}
		return stderr.String(), &gitError{command: subcommand(args), err: err, stderr: stderr.String()}
	}
	return stderr.String(), nil
}

func subcommand(args []string) string {
	for len(args) > 1 && args[0] == "-c" {
		args = args[2:]
	}
	return args[0]
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	line, _, _ := strings.Cut(s, "\n")
	if len(line) > outputLimit {
		line = line[:outputLimit]
	}
	return line
}

const (
	noExitCode   = -1
	someNotAdded = 1
)

type gitError struct {
	command string
	err     error
	stderr  string
}

func (e *gitError) Error() string {
	if e.exitCode() == noExitCode {
		return fmt.Sprintf("git %s: %v", e.command, e.err)
	}
	return fmt.Sprintf("git %s: %v: %s", e.command, e.err, firstLine(e.cause()))
}

func (e *gitError) Unwrap() error {
	return e.err
}

func (e *gitError) exitCode() int {
	if exit, ok := errors.AsType[*exec.ExitError](e.err); ok {
		return exit.ExitCode()
	}
	return noExitCode
}

func (e *gitError) onlyUnreadable() bool {
	if e.exitCode() != someNotAdded {
		return false
	}
	unreadable := false
	for line := range strings.SplitSeq(strings.TrimSpace(e.stderr), "\n") {
		switch {
		case unreadableLine(line):
			unreadable = true
		case !strings.HasPrefix(line, warningPrefix):
			return false
		}
	}
	return unreadable
}

func (e *gitError) cause() string {
	for line := range strings.SplitSeq(strings.TrimSpace(e.stderr), "\n") {
		if !unreadableLine(line) && !strings.HasPrefix(line, warningPrefix) {
			return line
		}
	}
	return e.stderr
}

func unreadableLine(line string) bool {
	if strings.HasPrefix(line, fatalPrefix) {
		return false
	}
	return strings.HasSuffix(line, deniedSuffix) || strings.HasSuffix(line, loopSuffix) || strings.HasSuffix(line, muslLoopSuffix) || strings.HasPrefix(line, noIndexPrefix)
}

func (e *gitError) metChangedFile() bool {
	met, changed := false, false
	for line := range strings.SplitSeq(strings.TrimSpace(e.stderr), "\n") {
		met = met || strings.HasPrefix(line, statPrefix) || strings.HasPrefix(line, openPrefix)
		changed = changed || met && strings.HasSuffix(line, goneSuffix) || strings.HasPrefix(line, shorterPrefix)
	}
	return changed
}

func (e *gitError) refusedPaths() []string {
	var found []string
	otherHash := false
	for line := range strings.SplitSeq(strings.TrimSpace(e.stderr), "\n") {
		if rel, ok := between(line, noIndexPrefix, folderSuffix); ok && otherHash {
			found = append(found, rel)
		}
		otherHash = line == otherHashLine
		if rel, ok := between(line, quotedPrefix, noCommitSuffix); ok {
			found = append(found, rel)
			continue
		}
		if rel, ok := between(line, invalidPrefix, "'"); ok {
			found = append(found, rel)
			continue
		}
		if rel, ok := between(line, notAddedPrefix, notAddedSuffix); ok {
			found = append(found, rel)
		}
	}
	return found
}

func between(line, prefix, suffix string) (string, bool) {
	if len(line) <= len(prefix)+len(suffix) || !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
		return "", false
	}
	return line[len(prefix) : len(line)-len(suffix)], true
}
