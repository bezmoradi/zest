package domain

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

type fileReader struct {
	flags    string
	values   string
	patterns string
	program  bool
	bare     bool
	accepts  func(program string) bool
}

const (
	sedAddress = `(?:[0-9]+|\$|/[^/\\\n]*/)`
	sedPrints  = `[pdq=]`
	sedReplace = `s(?:/[^/\n]*/[^/\n]*/|\|[^|\n]*\|[^|\n]*\||#[^#\n]*#[^#\n]*#|,[^,\n]*,[^,\n]*,)[gpI0-9]*`
	sedCommand = `\s*(?:` + sedAddress + `(?:,` + sedAddress + `)?)?\s*!?(?:` + sedPrints + `|` + sedReplace + `)\s*`

	standardInput = "stdin"
	gitNoPager    = "--no-pager"
)

var (
	plainSed = regexp.MustCompile(`^` + sedCommand + `(?:[;\n]` + sedCommand + `)*;?\s*$`)

	readsNothing = []string{
		":", "[", "basename", "builtin", "cd", "command", "dirname", "echo", "env", "eval", "false", "getconf", "hostname", "id", "ls", "mktemp", "nice", "nohup", "nproc",
		"printf", "pwd", "readlink", "realpath", "seq", "stat", "sw_vers", "test", "time", "timeout", "true", "type", "uname", "uuidgen", "which", "whoami",
	}
	gitReadsNothing = []string{"branch", "config", "describe", "for-each-ref", "log", "ls-files", "ls-tree", "merge-base", "remote", "rev-list", "rev-parse", "show", "symbolic-ref", "tag", "version", "--version"}
	gitPlainOptions = []string{
		"--abbrev-ref", "--absolute-git-dir", "--all", "--always", "--cached", "--count", "--dirty", "--get", "--git-common-dir", "--git-dir", "--is-inside-work-tree", "--list", "--merged",
		"--name-only", "--no-merges", "--oneline", "--reverse", "--short", "--show-current", "--show-prefix", "--show-toplevel", "--tags", "--verify", "-1", "-l", "-n", "-q", "-s",
	}
	gitPlainPrefixes = []string{"--abbrev=", "--date=", "--format=", "--match=", "--max-count=", "--pretty=", "--short=", "--sort="}

	fileReaders = map[string]fileReader{
		"cat":  {flags: "AbeEnstTuv"},
		"cut":  {flags: "ns", values: "bcdf"},
		"date": {flags: "jRu", values: "dv", bare: true},
		"grep": {flags: "EFGHhILilnoqsvwx", values: "ABCm", patterns: "e", program: true},
		"head": {flags: "qv0123456789", values: "cn"},
		"jq":   {flags: "CSceMnrs", program: true},
		"sed":  {flags: "Enru", patterns: "e", program: true, accepts: plainSed.MatchString},
		"sort": {flags: "Vbdfghinrsu", values: "kt"},
		"tail": {flags: "qrv0123456789", values: "bcn"},
		"wc":   {flags: "Lclmw"},
	}
)

func ReadsInput(command Call) bool {
	name, args := ProgramKey(command.Words[0]), command.Words[1:]
	switch {
	case Unread(command.Words[0]):
		return true
	case slices.Contains(readsNothing, name):
		return false
	case slices.Contains(shells, name):
		return readShell(name, args).readsInput()
	case name == "git":
		return gitReadsInput(args)
	}
	if in, ok := interpreterOf(name); ok && in.reads(args).idle == onlyTells {
		return false
	}
	reader, known := fileReaders[name]
	return !known || !reader.readsFiles(args)
}

func (r fileReader) readsFiles(args []string) bool {
	awaitsProgram, options, named := r.program, true, r.bare
	accepts := func(program string) bool { return !Unread(program) && (r.accepts == nil || r.accepts(program)) }
	for i := 0; i < len(args); i++ {
		word := args[i]
		switch {
		case Unread(word) && awaitsProgram:
			return false
		case options && word == "--":
			options = false
		case options && len(word) > 1 && word[0] == '-':
			letters := strings.TrimLeft(word[1:], r.flags)
			if letters == "" {
				continue
			}
			pattern := strings.IndexByte(r.patterns, letters[0]) >= 0
			if !pattern && strings.IndexByte(r.values, letters[0]) < 0 {
				return false
			}
			value := letters[1:]
			if value == "" {
				i++
				value = wordAt(args, i)
			}
			if pattern && !accepts(value) {
				return false
			}
			awaitsProgram = awaitsProgram && !pattern
		case awaitsProgram:
			if !accepts(word) {
				return false
			}
			awaitsProgram = false
		case r.bare:
		case !NamesFile(word):
			return false
		default:
			named = true
		}
	}
	return named
}

func gitReadsInput(args []string) bool {
	for len(args) > 1 && (args[0] == gitFolderFlag || args[0] == gitNoPager) {
		if args[0] == gitFolderFlag {
			args = args[1:]
		}
		args = args[1:]
	}
	if len(args) == 0 || !slices.Contains(gitReadsNothing, args[0]) {
		return true
	}
	return slices.ContainsFunc(args[1:], func(a string) bool {
		return Unread(a) || strings.HasPrefix(a, "-") && !slices.Contains(gitPlainOptions, a) &&
			!slices.ContainsFunc(gitPlainPrefixes, func(prefix string) bool { return strings.HasPrefix(a, prefix) })
	})
}

func NamesFile(word string) bool {
	name := Written(word)
	if Unread(word) {
		if name = strings.TrimSuffix(name, `"`); !strings.Contains(name, "/") {
			return false
		}
		name = name[strings.LastIndexByte(name, '/')+1:]
		if strings.ContainsAny(name, "$`\"'(){}<>\\") {
			return false
		}
	}
	if name == "" || name == "-" || name[0] == '+' || strings.ContainsAny(name, globChars) {
		return false
	}
	base := path.Base(path.Clean(FoldName(name)))
	return base != standardInput && strings.Trim(base, "0123456789") != ""
}

func namesUnclearly(script string) bool {
	return Unread(script) || strings.ContainsAny(script, globChars)
}
