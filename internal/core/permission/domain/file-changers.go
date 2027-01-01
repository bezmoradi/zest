package domain

import (
	"slices"
	"strings"
)

const (
	desktopProgram = "gio"
	trashProgram   = "trash"
	addressMark    = "://"
	versionMarks   = "0123456789.-"
)

var (
	trashPrograms = []string{trashProgram, "trash-put", "rmtrash"}
	deleters      = append([]string{"rm", "rmdir", "unlink", "shred", "srm"}, trashPrograms...)
	sourcers      = []string{"source", "."}
	desktopVerbs  = map[string]string{"copy": copyProgram, "move": moveProgram, "remove": "rm", trashProgram: trashProgram}

	otherChangers = []string{
		"sftp", "ssh", "nc", "ncat", "netcat", "socat", "ftp", "lftp", "rclone", "gsutil", "telnet",
		"chmod", "chown", "chgrp", "emacs",
		"npx", "pnpx", "bunx", "uvx", "java",
	}
)

func changesFiles(name string) bool {
	_, runsCode := interpreterOf(name)
	return rewritesFiles(name) || runsCode || name == "dd" || publishers[name] != nil || cloudTools[name].judge != nil || commandWrappers[name].verb != "" ||
		formatsDisk(name) || slices.Contains(sourcers, name) || slices.Contains(deleters, name) || writesFiles(name) && !slices.Contains(offeredAlone, writerNamed(name)) ||
		slices.Contains(otherChangers, strings.TrimRight(name, versionMarks))
}

func Deletes(words []string) bool {
	program := ProgramKey(words[0])
	switch {
	case slices.Contains(deleters, program), slices.Contains(deleters, desktopCommand(words)):
		return true
	case program == "git" && len(words) > 1 && words[1] == "clean":
		return true
	case program == "git" && len(words) > 2 && words[1] == "reset" && slices.Contains(words[2:], "--hard"):
		return true
	}
	return program == "find" && slices.Contains(words[1:], "-delete")
}

func desktopCommand(words []string) string {
	if ProgramKey(words[0]) != desktopProgram {
		return ""
	}
	return desktopVerbs[wordAt(words, 1)]
}

func (c Call) onDesktop() Call {
	program := desktopCommand(c.Words)
	c.Typed = desktopProgram + " " + c.Words[1]
	c = c.from(1)
	c.Words = slices.Clone(c.Words)
	c.Words[0] = program
	for i, word := range c.Words {
		if strings.Contains(word, addressMark) && !Unread(word) {
			c.Words[i] = UnreadWord(word)
		}
	}
	return c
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
