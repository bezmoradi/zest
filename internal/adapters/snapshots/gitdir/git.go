package gitdir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	quotedPrefix   = "error: '"
	noCommitSuffix = "/' does not have a commit checked out"
	invalidPrefix  = "error: invalid path '"
	notAddedPrefix = "error: unable to add '"
	notAddedSuffix = "' to index"
	fatalPrefix    = "fatal: "
	addFailed      = fatalPrefix + "adding files failed"
	statPrefix     = fatalPrefix + "unable to stat '"
	folderPrefix   = "warning: could not open directory '"
	openPrefix     = "error: open(\""
	deniedSuffix   = ": Permission denied"
	takeTimeout    = 5 * time.Second
	waitDelay      = time.Second
	emptyTree      = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	outputLimit    = 4096
)

var ErrNoGit = errors.New("git isn't installed")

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
	"advice.addEmbeddedRepo=false",
	"init.defaultBranch=snapshots",
	"core.sharedRepository=0600",
}

type git struct {
	path    string
	gitDir  string
	root    string
	environ []string

	foldsCase bool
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

func (g *git) output(ctx context.Context, stdin []byte, args ...string) (out []byte, messages string, err error) {
	full := make([]string, 0, 2*len(fixedSettings)+2+len(args))
	for _, s := range fixedSettings {
		full = append(full, "-c", s)
	}
	full = append(full, "-c", "core.ignoreCase="+strconv.FormatBool(g.foldsCase))
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, g.path, full...)
	cmd.Dir = g.root
	cmd.Env = g.environ
	cmd.WaitDelay = waitDelay
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, "", fmt.Errorf("git %s stopped: %w", subcommand(args), ctx.Err())
		}
		return nil, stderr.String(), &gitError{command: subcommand(args), err: err, stderr: stderr.String()}
	}
	return stdout.Bytes(), stderr.String(), nil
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

type gitError struct {
	command string
	err     error
	stderr  string
}

func (e *gitError) Error() string {
	return fmt.Sprintf("git %s: %v: %s", e.command, e.err, firstLine(e.stderr))
}

func (e *gitError) Unwrap() error {
	return e.err
}

func (e *gitError) onlyUnreadable() bool {
	lines := strings.Split(strings.TrimSpace(e.stderr), "\n")
	for _, line := range lines {
		if !unreadableLine(line) {
			return false
		}
	}
	return len(lines) > 0 && lines[0] != ""
}

func unreadableLine(line string) bool {
	return !strings.HasPrefix(line, fatalPrefix) && strings.HasSuffix(line, deniedSuffix) || strings.HasPrefix(line, "error: unable to index file ")
}

func (e *gitError) refusedPaths() []string {
	var found []string
	for line := range strings.SplitSeq(strings.TrimSpace(e.stderr), "\n") {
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
			continue
		}
		if line != addFailed && !unreadableLine(line) {
			return nil
		}
	}
	return found
}

func (e *gitError) closedFolder() (string, bool) {
	for line := range strings.SplitSeq(e.stderr, "\n") {
		if rel, ok := between(line, statPrefix, "'"+deniedSuffix); ok {
			slash := strings.LastIndexByte(rel, '/')
			return rel[:slash+1], slash > 0
		}
	}
	return "", false
}

func unreadPaths(messages string) []string {
	var found []string
	for line := range strings.SplitSeq(messages, "\n") {
		if folder, ok := between(line, folderPrefix, "'"+deniedSuffix); ok {
			found = append(found, strings.TrimSuffix(folder, "/")+"/")
		} else if file, ok := between(line, openPrefix, "\")"+deniedSuffix); ok {
			found = append(found, file)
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
