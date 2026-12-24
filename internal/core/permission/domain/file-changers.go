package domain

import (
	"slices"
	"strings"
)

const versionDigits = "0123456789."

var (
	deleters = []string{"rm", "rmdir", "unlink", "shred"}
	sourcers = []string{"source", "."}

	otherChangers = []string{
		"scp", "sftp", "ssh", "nc", "ncat", "netcat", "socat", "ftp", "lftp", "rclone", "gsutil", "telnet",
		"chmod", "chown", "chgrp", "trash", "srm", "zip", "emacs",
		"npx", "pnpx", "bunx", "uvx", "java", "lua", "luajit",
	}
)

func changesFiles(name string) bool {
	_, rewrites := rewriters[name]
	_, runsCode := interpreterOf(name)
	return rewrites || runsCode || name == "dd" || publishers[name] != nil || cloudTools[name].judge != nil || commandWrappers[name].verb != "" ||
		formatsDisk(name) || slices.Contains(sourcers, name) || slices.Contains(vims, name) || slices.Contains(deleters, name) || slices.Contains(fileWriters, name) ||
		slices.Contains(otherChangers, strings.TrimRight(name, versionDigits))
}

func formatsDisk(name string) bool {
	return strings.HasPrefix(name, "mkfs")
}

func (e Entry) OpensFileChanger() bool {
	return e.Prefix && slices.ContainsFunc(Reach(nil, Call{Words: e.Words}).Words(), func(words []string) bool {
		name := ProgramKey(words[0])
		return changesFiles(name) && !slices.ContainsFunc(words[1:], func(word string) bool { return !strings.HasPrefix(word, "-") && word != commandWrappers[name].verb })
	})
}
