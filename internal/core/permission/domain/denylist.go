package domain

import (
	"slices"
	"strconv"
	"strings"
)

const MaxShellDepth = 4

var DenyNestingDetail = "more than " + strconv.Itoa(MaxShellDepth) + " nested shell strings"

const DenyEffortDetail = "a command too long or too nested to check"

var gnuTools = []string{
	"awk", "b2sum", "base32", "base64", "basename", "basenc", "cat", "chcon", "chgrp", "chmod", "chown", "chroot", "cksum", "comm", "cp", "csplit", "cut", "date", "dd", "df", "dir", "dircolors",
	"dirname", "echo", "egrep", "env", "expand", "expr", "factor", "false", "fgrep", "find", "fmt", "fold", "grep", "groups", "head", "hostid", "id", "indent", "install", "join", "kill", "link",
	"ln", "locate", "logname", "ls", "make", "md5sum", "mkdir", "mkfifo", "mknod", "mktemp", "mv", "nice", "nl", "nohup", "nproc", "numfmt", "od", "paste", "pathchk", "pinky", "pr", "printenv",
	"printf", "ptx", "pwd", "readlink", "realpath", "rm", "rmdir", "runcon", "sed", "seq", "sha1sum", "sha224sum", "sha256sum", "sha384sum", "sha512sum", "shred", "shuf", "sleep", "sort", "split",
	"stat", "stdbuf", "stty", "sum", "sync", "tac", "tail", "tar", "tee", "test", "time", "timeout", "touch", "tr", "true", "truncate", "tsort", "tty", "uname", "unexpand", "uniq", "unlink",
	"updatedb", "uptime", "users", "vdir", "wc", "which", "who", "whoami", "xargs", "yes",
}

type Denylist struct {
	Entries []Entry
}

func (d Denylist) Match(calls [][]string) (Entry, bool) {
	at, ok := matchCalls(d.Entries, calls)
	if !ok {
		return Entry{}, false
	}
	return d.Entries[at], true
}

func matchCalls(entries []Entry, calls [][]string) (at int, ok bool) {
	folded := make([]Entry, len(entries))
	for i, e := range entries {
		folded[i] = Entry{Words: withFoldedProgram(e.Words), Prefix: e.Prefix}
	}
	for _, words := range calls {
		if len(words) == 0 {
			continue
		}
		program, args := foldedProgram(words)
		if at := slices.IndexFunc(folded, func(e Entry) bool { return e.names(program, args) }); at >= 0 {
			return at, true
		}
	}
	return 0, false
}

func withFoldedProgram(words []string) []string {
	if len(words) == 0 {
		return words
	}
	program, args := foldedProgram(words)
	return append([]string{program}, args...)
}

func foldedProgram(words []string) (string, []string) {
	program := ProgramKey(words[0])
	rest := words[1:]
	switch program {
	case "git":
		_, at := gitOwnOptions(rest)
		rest = rest[at:]
		if len(rest) > 0 && slices.Contains(gitGroups, rest[0]) {
			rest = withVerbFirst(rest)
		}
	case zestProgram:
		rest = zestSubcommand(rest)
	}
	return program, rest
}

const maxProgramName = 1024

func ProgramKey(word string) string {
	program := programName(word)
	if len(program) > maxProgramName {
		return program
	}
	program = FoldName(program)
	if trimmed, ok := strings.CutSuffix(program, ".exe"); ok && trimmed != "" {
		program = trimmed
	}
	if tool, ok := strings.CutPrefix(program, "g"); ok && slices.Contains(gnuTools, tool) {
		return tool
	}
	return program
}

func zestSubcommand(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") && words[0] != "--" {
		option := words[0]
		words = words[1:]
		if option == zestConfigOption && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}
