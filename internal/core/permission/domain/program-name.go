package domain

import (
	"slices"
	"strconv"
	"strings"
)

const (
	MaxShellDepth  = 4
	maxProgramName = 1024

	DenyEffortDetail = "a command too long or too nested to check"
)

var DenyNestingDetail = "more than " + strconv.Itoa(MaxShellDepth) + " nested shell strings"

var gnuTools = []string{
	"awk", "b2sum", "base32", "base64", "basename", "basenc", "cat", "chcon", "chgrp", "chmod", "chown", "chroot", "cksum", "comm", "cp", "csplit", "cut", "date", "dd", "df", "dir", "dircolors",
	"dirname", "echo", "egrep", "env", "expand", "expr", "factor", "false", "fgrep", "find", "fmt", "fold", "grep", "groups", "head", "hostid", "id", "indent", "install", "join", "kill", "link",
	"ln", "locate", "logname", "ls", "make", "md5sum", "mkdir", "mkfifo", "mknod", "mktemp", "mv", "nice", "nl", "nohup", "nproc", "numfmt", "od", "paste", "pathchk", "pinky", "pr", "printenv",
	"printf", "ptx", "pwd", "readlink", "realpath", "rm", "rmdir", "runcon", "sed", "seq", "sha1sum", "sha224sum", "sha256sum", "sha384sum", "sha512sum", "shred", "shuf", "sleep", "sort", "split",
	"stat", "stdbuf", "stty", "sum", "sync", "tac", "tail", "tar", "tee", "test", "time", "timeout", "touch", "tr", "true", "truncate", "tsort", "tty", "uname", "unexpand", "uniq", "unlink",
	"updatedb", "uptime", "users", "vdir", "wc", "which", "who", "whoami", "xargs", "yes",
}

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

func programName(word string) string {
	name := word[strings.LastIndexByte(word, '/')+1:]
	if found, ok := strings.CutPrefix(name, zshLookup); ok && name == word {
		name = found
	}
	if Unread(word) && name != word {
		name = strings.TrimSuffix(name, `"`)
	}
	if name != "" {
		return name
	}
	return word
}
