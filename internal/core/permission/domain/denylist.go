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
	return matchCalls(d.Entries, calls)
}

func matchCalls(entries []Entry, calls [][]string) (Entry, bool) {
	folded := make([]Entry, len(entries))
	for i, e := range entries {
		folded[i] = Entry{Words: withFoldedProgram(e.Words), Prefix: e.Prefix}
	}
	for _, words := range calls {
		named := withFoldedProgram(words)
		if at := slices.IndexFunc(folded, func(e Entry) bool { return e.Matches(named) }); at >= 0 {
			return entries[at], true
		}
	}
	return Entry{}, false
}

func withFoldedProgram(words []string) []string {
	if len(words) == 0 {
		return words
	}
	program := ProgramKey(words[0])
	rest := words[1:]
	switch program {
	case "git":
		rest = gitSubcommand(rest)
	case zestProgram:
		rest = zestSubcommand(rest)
	}
	return append([]string{program}, rest...)
}

func ProgramKey(word string) string {
	program := FoldName(programName(word))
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

var gitOptionsWithValue = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env", "--list-cmds", "--attr-source"}

func gitSubcommand(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") && words[0] != "--" {
		option := words[0]
		words = words[1:]
		if slices.Contains(gitOptionsWithValue, option) && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}
