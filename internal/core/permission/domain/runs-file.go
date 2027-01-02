package domain

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

const (
	packageFile       = "package.json"
	maxCommandsNamed  = 3
	runsFileOne       = " runs this file without asking"
	runsFileMany      = " run this file without asking"
	packageRunCommand = "run"
	runsUnread        = "Zest can't list the project folder, so it can't tell whether an allowlisted command runs this file: %v"
)

var (
	makeFiles       = []string{"GNUmakefile", "makefile", "Makefile"}
	makePrograms    = []string{"make", "gmake"}
	packagePrograms = []string{"npm", "pnpm", "yarn"}
	packageScripts  = []string{"test", "start"}
	scriptPrograms  = []string{"sh", "bash", "zsh", "dash", "node", "python", "python3", "ruby", "perl"}
)

func (e Entry) RunsFile(edit EditChange, root string, rootNames []string) bool {
	if len(e.Words) == 0 {
		return false
	}
	file := e.fileRun(root, rootNames, edit.Create)
	return file != "" && (file == edit.Path || file == edit.Target)
}

func (e Entry) fileRun(root string, rootNames []string, created bool) string {
	program, args := e.Words[0], e.Words[1:]
	switch {
	case strings.Contains(program, "/"):
		if created {
			return ""
		}
		return below(root, program)
	case slices.Contains(makePrograms, program):
		if slices.ContainsFunc(args, flagWord) {
			return ""
		}
		for _, name := range makeFiles {
			if slices.Contains(rootNames, name) {
				return filepath.Join(root, name)
			}
		}
	case slices.Contains(packagePrograms, program):
		if e.runsPackageScript(args) {
			return filepath.Join(root, packageFile)
		}
	case slices.Contains(scriptPrograms, program) && len(args) > 0 && !flagWord(args[0]):
		return below(root, args[0])
	}
	return ""
}

func (e Entry) runsPackageScript(args []string) bool {
	if end := slices.Index(args, "--"); end >= 0 {
		args = args[:end]
	}
	if len(args) == 0 || slices.ContainsFunc(args, flagWord) {
		return false
	}
	return slices.Contains(packageScripts, args[0]) || args[0] == packageRunCommand && (e.Prefix || len(args) > 1)
}

func flagWord(word string) bool {
	return strings.HasPrefix(word, "-")
}

func below(root, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}

func (e Entry) command() string {
	if e.Prefix {
		return e.PrefixMeans()
	}
	return strings.Join(e.Words, " ")
}

func RunsUnread(err error) string {
	return fmt.Sprintf(runsUnread, err)
}

func RunFile(entries []Entry) string {
	named := make([]string, 0, maxCommandsNamed+1)
	for i, e := range entries {
		if i == maxCommandsNamed {
			more := len(entries) - i
			named = append(named, fmt.Sprintf("%d more", more))
			break
		}
		named = append(named, e.command())
	}
	switch len(named) {
	case 0:
		return ""
	case 1:
		return named[0] + runsFileOne
	}
	return strings.Join(named[:len(named)-1], ", ") + " and " + named[len(named)-1] + runsFileMany
}
