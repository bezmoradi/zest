package domain

import (
	"slices"
	"strings"
)

type fileReader struct {
	options

	program bool
}

var (
	readsNothing = []string{
		":", "[", "arch", "basename", "builtin", "cd", "command", "date", "df", "dirname", "du", "echo", "env", "eval", "false", "find", "getconf", "hostname", "id", "ls", "mktemp", "nice", "nohup", "nproc",
		"printf", "pwd", "readlink", "realpath", "seq", "stat", "sw_vers", "test", "time", "timeout", "true", "type", "uname", "uuidgen", "which", "whoami",
	}
	gitReadsNothing = []string{
		"blame", "branch", "config", "describe", "diff", "for-each-ref", "log", "ls-files", "ls-tree", "merge-base", "name-rev", "remote", "rev-list", "rev-parse", "show", "status", "symbolic-ref",
		"tag", "version",
	}
	gitStdinOptions = []string{"--stdin", "--batch", "--pathspec-from-file", "--no-index"}

	lineLong    = map[option][]string{optValue: {"bytes", "lines"}}
	grepOptions = options{short: table(map[option][]byte{optValue: []byte("ABCDdm"), optScript: []byte("ef")}), long: table(map[option][]string{optValue: {"after-context", "before-context", "context", "exclude", "include", "max-count"}, optScript: {"file", "regexp"}})}
	lineOnly    = options{short: table(map[option][]byte{optValue: []byte("cn")}), long: table(lineLong)}
	fileReaders = map[string]fileReader{
		"awk":   {options: options{short: table(map[option][]byte{optValue: []byte("Fv"), optScript: []byte("f")})}, program: true},
		"cat":   {},
		"cut":   {options: options{short: table(map[option][]byte{optValue: []byte("bcdf")}), long: table(map[option][]string{optValue: {"bytes", "characters", "delimiter", "fields", "output-delimiter"}})}},
		"egrep": {options: grepOptions, program: true},
		"fgrep": {options: grepOptions, program: true},
		"grep":  {options: grepOptions, program: true},
		"head":  {options: lineOnly},
		"jq":    {options: options{short: table(map[option][]byte{optValue: []byte("L"), optScript: []byte("f")}), long: table(map[option][]string{optValue: {"indent"}, optScript: {"from-file"}})}, program: true},
		"sed":   {options: options{short: table(map[option][]byte{optScript: []byte("ef")}), long: table(map[option][]string{optScript: {"expression", "file"}})}, program: true},
		"sort":  {options: options{short: table(map[option][]byte{optValue: []byte("STkot")}), long: table(map[option][]string{optValue: {"buffer-size", "field-separator", "key", "output", "temporary-directory"}})}},
		"tail":  {options: lineOnly},
		"wc":    {},
	}
)

func ReadsInput(command Call) bool {
	name, args := ProgramKey(command.Words[0]), command.Words[1:]
	if Unread(command.Words[0]) || slices.ContainsFunc(args, NamesInput) {
		return true
	}
	switch {
	case slices.Contains(readsNothing, name):
		return false
	case slices.Contains(shells, name):
		return !slices.ContainsFunc(args, func(a string) bool { return shortFlag(a, 'c') })
	case name == "git":
		rest := gitSubcommand(args)
		return len(rest) == 0 || !slices.Contains(gitReadsNothing, rest[0]) || slices.ContainsFunc(rest, func(a string) bool {
			return slices.ContainsFunc(gitStdinOptions, func(option string) bool { return strings.HasPrefix(a, option) })
		})
	}
	reader, known := fileReaders[name]
	if !known || slices.ContainsFunc(args, reader.guesses) {
		return true
	}
	given := reader.arguments(args)
	files := given.operands
	if reader.program && !given.has(optScript) {
		files = files[min(1, len(files)):]
	}
	return !slices.ContainsFunc(files, func(file string) bool { return name != "awk" || !strings.Contains(file, "=") })
}

func (r fileReader) guesses(arg string) bool {
	name, long := strings.CutPrefix(arg, "--")
	return long && name != "" && !strings.Contains(name, "=") && r.named(name) == optUnknown
}

func NamesInput(word string) bool {
	written := Written(word)
	return slices.Contains(stdinNames, written) || openFile(written)
}

func spellsInput(word string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(Written(word), func(r rune) bool { return strings.ContainsRune(" \t\n=\"'`()$<", r) }), NamesInput)
}
