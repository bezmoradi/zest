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
	runs     []string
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

	unfinished bool
}

var (
	interpreters = map[string]interpreter{
		"python":    {code: "cm", takes: "WX"},
		"node":      {code: "ep", codeLong: []string{"--eval", "--print", "--run", "--test"}, takes: "rC", takeLong: []string{"--require", "--import", "--loader", "--conditions", "--env-file"}},
		"perl":      {code: "eE", takes: "IMm"},
		"ruby":      {code: "e", takes: "ICEr"},
		"php":       {code: "rBREFSf", codeLong: []string{"--run", "--file", "--server"}, takes: "dcz", takeLong: []string{"--define", "--php-ini"}},
		"deno":      {codeLong: []string{"--version", "--help"}, runs: []string{"run", "serve", "test", "bench"}, evals: "eval"},
		"bun":       {code: "ep", codeLong: []string{"--eval", "--print", "--version", "--help"}, takes: "rc", takeLong: []string{"--preload", "--cwd", "--config"}, runs: []string{"run"}},
		"pipx":      {codeLong: []string{"--spec"}, takeLong: []string{"--python", "--pip-args", "--index-url", "--with", "--backend"}, runs: []string{"run"}},
		"osascript": {code: "e", takes: "ls"},
	}
	openFileFolders = []string{"/dev/fd/", "/proc/self/fd/"}

	stdinNames = []string{"-", "/dev/stdin", "/dev/fd/0", "/proc/self/fd/0"}
)

func programHold(name string, call Call) string {
	if name == "source" || name == "." {
		return sourceHold(call)
	}
	p, ok := call.program()
	if !ok {
		return ""
	}
	words := call.Words
	if call.runByUV() {
		words = call.Wrapper
	}
	downloaded := func(word string) bool { return slices.Contains(call.Downloaded, word) }
	switch {
	case slices.ContainsFunc(p.code, downloaded), slices.ContainsFunc(p.code, isWebAddress), isWebAddress(p.script):
		return HoldOn(HoldDownloadProgram, shown(words))
	case openFile(p.script), Unread(p.script) && (strings.HasPrefix(Written(p.script), "<(") || downloaded(p.script)), p.unfinished && call.Args.Kind != InputNone:
		return HoldOn(HoldUnreadCommand, shown(words))
	case call.Stdin.Kind >= InputHidden && p.fromInput:
		return HoldOn(HoldStdinProgram, shown(words))
	}
	return ""
}

func sourceHold(call Call) string {
	args := call.Words[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	switch {
	case len(args) == 0:
		return ""
	case Unread(args[0]), openFile(args[0]):
		return HoldOn(HoldUnreadCommand, shown(call.Words))
	case call.Stdin.Kind != InputNone && slices.Contains(stdinNames, args[0]):
		return HoldOn(HoldStdinScript, shown(call.Words))
	}
	return ""
}

func openFile(name string) bool {
	return !slices.Contains(stdinNames, name) && slices.ContainsFunc(openFileFolders, func(folder string) bool { return strings.HasPrefix(name, folder) })
}

func (c Call) program() (program, bool) {
	if c.runByUV() {
		return program{fromInput: !isWebAddress(c.Words[0]), script: c.Words[0]}, true
	}
	known, ok := interpreterOf(ProgramKey(c.Words[0]))
	if !ok {
		return program{}, false
	}
	return known.reads(c.Words[1:]), true
}

func (c Call) runByUV() bool {
	return len(c.Wrapper) > 0 && ProgramKey(c.Wrapper[0]) == "uv" && (slices.Contains(stdinNames, c.Words[0]) || isWebAddress(c.Words[0]))
}

func isWebAddress(word string) bool {
	address := strings.TrimPrefix(strings.ToLower(Written(word)), "git+")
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
			case slices.Contains(runs, word):
				runs = nil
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
		if !takesNext {
			continue
		}
		if i+1 == len(args) {
			p.unfinished = kind == flagCode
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

func Downloader(commands []Call) (string, bool) {
	for _, command := range commands {
		if name := ProgramKey(command.Words[0]); slices.Contains(downloaders, name) {
			return name, true
		}
	}
	return "", false
}
