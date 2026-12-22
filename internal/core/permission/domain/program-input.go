package domain

import (
	"slices"
	"strings"
)

type interpreter struct {
	code     string
	codeLong []string
	takes    string
	takeLong []string
	runs     string
	evals    string
}

type flagKind int

const (
	flagOther flagKind = iota
	flagCode
	flagValue
)

type program struct {
	fromInput bool
	code      []string
	script    string
}

var (
	interpreters = map[string]interpreter{
		"python":    {code: "cm", takes: "WX"},
		"node":      {code: "ep", codeLong: []string{"--eval", "--print", "--run", "--test"}, takes: "rC", takeLong: []string{"--require", "--import", "--loader", "--conditions", "--env-file"}},
		"perl":      {code: "eE", takes: "IMm"},
		"ruby":      {code: "e", takes: "ICEr"},
		"php":       {code: "rBREFSf", codeLong: []string{"--run", "--file", "--server"}, takes: "dcz", takeLong: []string{"--define", "--php-ini"}},
		"deno":      {codeLong: []string{"--version", "--help"}, runs: "run", evals: "eval"},
		"bun":       {code: "ep", codeLong: []string{"--eval", "--print", "--version", "--help"}, takes: "rc", takeLong: []string{"--preload", "--cwd", "--config"}, runs: "run"},
		"osascript": {code: "e", takes: "ls"},
	}
	stdinNames = []string{"-", "/dev/stdin", "/dev/fd/0", "/proc/self/fd/0"}
)

func programHold(name string, words []string, call Call, before [][]string) string {
	if name == "source" || name == "." {
		return sourceHold(words, call)
	}
	known, ok := interpreterOf(name)
	if !ok {
		return ""
	}
	p := known.reads(words[1:])
	switch {
	case slices.ContainsFunc(p.code, substitutesDownload):
		return HoldOn(HoldDownloadProgram, shown(words))
	case Unread(p.script) && (strings.HasPrefix(Written(p.script), "<(") || substitutesDownload(p.script)):
		return HoldOn(HoldUnreadCommand, shown(words))
	case call.Stdin && p.fromInput && !fedByXargs(before):
		return HoldOn(HoldStdinProgram, shown(words))
	}
	return ""
}

func sourceHold(words []string, call Call) string {
	args := words[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	switch {
	case len(args) == 0:
		return ""
	case Unread(args[0]):
		return HoldOn(HoldUnreadCommand, shown(words))
	case call.Stdin && slices.Contains(stdinNames, args[0]):
		return HoldOn(HoldStdinScript, shown(words))
	}
	return ""
}

func fedByXargs(before [][]string) bool {
	return slices.ContainsFunc(before, func(w []string) bool { return len(w) > 0 && ProgramKey(w[0]) == "xargs" })
}

func interpreterOf(name string) (interpreter, bool) {
	name = strings.TrimRight(name, "0123456789.")
	if name == "nodejs" {
		name = "node"
	}
	known, ok := interpreters[name]
	return known, ok
}

func (in interpreter) reads(args []string) program {
	var p program
	runs := in.runs
	for i := 0; i < len(args); i++ {
		word := Written(args[i])
		if word == "--" {
			continue
		}
		if word == "-" || !strings.HasPrefix(word, "-") {
			switch {
			case len(p.code) > 0:
				return p
			case runs != "" && word == runs:
				runs = ""
				continue
			case in.evals != "" && word == in.evals:
				p.code = args[i+1:]
				return p
			}
			p.script = args[i]
			p.fromInput = slices.Contains(stdinNames, word)
			return p
		}
		kind, takesNext := in.flag(word)
		if kind == flagCode {
			p.code = append(p.code, args[i])
		}
		if !takesNext || i+1 == len(args) {
			continue
		}
		i++
		if kind == flagCode {
			p.code = append(p.code, args[i])
		}
	}
	p.fromInput = len(p.code) == 0
	return p
}

func (in interpreter) flag(word string) (flagKind, bool) {
	if strings.HasPrefix(word, "--") {
		name, _, attached := strings.Cut(word, "=")
		switch {
		case slices.Contains(in.codeLong, name):
			return flagCode, !attached
		case slices.Contains(in.takeLong, name):
			return flagValue, !attached
		}
		return flagOther, false
	}
	letters := word[1:]
	for i, letter := range letters {
		rest := letters[i+1:]
		switch {
		case strings.ContainsRune(in.takes, letter):
			return flagValue, rest == ""
		case strings.ContainsRune(in.code, letter):
			return flagCode, strings.Trim(rest, in.code) == ""
		}
	}
	return flagOther, false
}

func substitutesDownload(word string) bool {
	written := Written(word)
	if !Unread(word) || !strings.Contains(written, "$(") && !strings.Contains(written, "`") {
		return false
	}
	return slices.ContainsFunc(strings.FieldsFunc(written, func(r rune) bool { return strings.ContainsRune(" \t\n/;|&()`\"'", r) }), func(part string) bool {
		return slices.Contains(downloaders, ProgramKey(part))
	})
}
