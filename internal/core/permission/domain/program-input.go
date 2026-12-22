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
	p, ok := programOf(words, before)
	if !ok {
		return ""
	}
	if runByUV(words, before) {
		words = before[len(before)-1]
	}
	downloaded := func(word string) bool { return slices.Contains(call.Downloaded, word) }
	switch {
	case slices.ContainsFunc(p.code, downloaded), isWebAddress(p.script):
		return HoldOn(HoldDownloadProgram, shown(words))
	case Unread(p.script) && (strings.HasPrefix(Written(p.script), "<(") || downloaded(p.script)):
		return HoldOn(HoldUnreadCommand, shown(words))
	case call.Stdin == InputHidden && p.fromInput && !fedByXargs(before):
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
	case call.Stdin != InputNone && slices.Contains(stdinNames, args[0]):
		return HoldOn(HoldStdinScript, shown(words))
	}
	return ""
}

func fedByXargs(before [][]string) bool {
	return slices.ContainsFunc(before, func(w []string) bool { return len(w) > 0 && ProgramKey(w[0]) == "xargs" })
}

func programOf(words []string, before [][]string) (program, bool) {
	if runByUV(words, before) {
		return program{fromInput: !isWebAddress(words[0]), script: words[0]}, true
	}
	known, ok := interpreterOf(ProgramKey(words[0]))
	if !ok {
		return program{}, false
	}
	return known.reads(words[1:]), true
}

func runByUV(words []string, before [][]string) bool {
	return len(before) > 0 && ProgramKey(before[len(before)-1][0]) == "uv" && (slices.Contains(stdinNames, words[0]) || isWebAddress(words[0]))
}

func isWebAddress(word string) bool {
	address := strings.ToLower(Written(word))
	return strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")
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

func Downloads(words []string) bool {
	return slices.ContainsFunc(Unwrap(words).Commands, func(command []string) bool {
		return len(command) > 0 && slices.Contains(downloaders, ProgramKey(command[0]))
	})
}
