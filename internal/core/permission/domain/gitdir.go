package domain

import (
	"slices"
	"strings"
)

const GitFileLimit = 4 << 10

func GitDirLine(content string) (string, bool) {
	line, _, _ := strings.Cut(content, "\n")
	line = strings.TrimSuffix(line, "\r")
	rest, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return "", false
	}
	target := strings.TrimSpace(rest)
	return target, target != ""
}

func InsideGitDir(gitDirs []string, paths ...string) bool {
	return slices.ContainsFunc(gitDirs, func(dir string) bool {
		return dir != "" && slices.ContainsFunc(paths, func(p string) bool { return p != "" && within(p, dir) })
	})
}
