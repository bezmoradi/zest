package domain

import (
	"slices"
	"strings"
)

var deleters = []string{"rm", "rmdir", "unlink", "shred"}

func changesFiles(name string) bool {
	_, rewrites := rewriters[name]
	_, runsCode := interpreterOf(name)
	return rewrites || runsCode || name == "dd" || publishers[name] != nil || cloudTools[name].judge != nil ||
		slices.Contains(deleters, name) || slices.Contains(fileWriters, name)
}

func (e Entry) OpensFileChanger() bool {
	return e.Prefix && slices.ContainsFunc(Reach(nil, Call{Words: e.Words}).Words(), func(words []string) bool {
		return changesFiles(ProgramKey(words[0])) && !slices.ContainsFunc(words[1:], func(word string) bool { return !strings.HasPrefix(word, "-") })
	})
}
