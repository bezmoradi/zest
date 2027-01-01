package domain

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

type interpreter struct {
	options

	runs  []string
	evals string
}

type idleness int

const (
	runsProgram idleness = iota
	onlyChecks
	onlyTells
)

type program struct {
	fromInput bool
	code      []string
	script    string

	unfinished bool
	idle       idleness
}

var (
	tellsLong    = table(map[option][]string{optTells: {"version", "help"}})
	interpreters = map[string]interpreter{
		"python": {short: table(map[option][]byte{optCode: []byte("cm"), optValue: []byte("WX"), optTells: []byte("Vh")}), long: tellsLong},
		"node": {
			exact: true,
			short: table(map[option][]byte{optCode: []byte("ep"), optValue: []byte("rC"), optCheck: []byte("c"), optTells: []byte("vh")}),
			long: table(map[option][]string{
				optCode:  {"eval", "print", "run", "test"},
				optFlag:  {"no-warnings"},
				optCheck: {"check"},
				optTells: {"version", "help"},
				optValue: {
					"allow-fs-read", "allow-fs-write", "build-snapshot-config", "conditions", "cpu-prof-dir", "cpu-prof-interval", "cpu-prof-name", "diagnostic-dir", "disable-proto", "disable-warning",
					"dns-result-order", "env-file", "env-file-if-exists", "experimental-config-file", "experimental-default-type", "experimental-loader", "experimental-sea-config", "heap-prof-dir",
					"heap-prof-interval", "heap-prof-name", "heapsnapshot-near-heap-limit", "heapsnapshot-signal", "icu-data-dir", "import", "input-type", "inspect-port", "inspect-publish-uid",
					"loader", "localstorage-file", "max-http-header-size", "network-family-autoselection-attempt-timeout", "openssl-config", "redirect-warnings", "report-dir", "report-directory",
					"report-filename", "report-signal", "require", "secure-heap", "secure-heap-min", "stack-trace-limit", "test-concurrency", "test-coverage-exclude", "test-coverage-include",
					"test-global-setup", "test-isolation", "test-name-pattern", "test-reporter", "test-reporter-destination", "test-shard", "test-skip-pattern", "test-timeout", "title",
					"tls-cipher-list", "tls-keylog", "trace-event-categories", "trace-event-file-pattern", "trace-require-module", "unhandled-rejections", "use-largepages", "v8-pool-size", "watch-path",
				},
			}),
		},
		"perl": {short: table(map[option][]byte{optCode: []byte("eE"), optValue: []byte("IMm"), optTells: []byte("vh")}), long: tellsLong},
		"ruby": {short: table(map[option][]byte{optCode: []byte("e"), optValue: []byte("ICEr"), optFlag: []byte("w"), optCheck: []byte("c"), optTells: []byte("h")}), long: tellsLong},
		"php": {
			exact: true,
			short: table(map[option][]byte{optCode: []byte("rBREFSf"), optValue: []byte("dcz"), optFlag: []byte("nq"), optCheck: []byte("l"), optTells: []byte("vh")}),
			long:  table(map[option][]string{optCode: {"run", "file", "server"}, optValue: {"define", "php-ini"}, optCheck: {"syntax-check"}, optTells: {"version", "help"}}),
		},
		"deno": {exact: true, short: table(map[option][]byte{optTells: []byte("Vh")}), long: tellsLong, runs: []string{"run", "serve", "test", "bench"}, evals: "eval"},
		"bun": {
			exact: true,
			short: table(map[option][]byte{optCode: []byte("ep"), optValue: []byte("rc"), optTells: []byte("vh")}),
			long:  table(map[option][]string{optCode: {"eval", "print"}, optTells: {"version", "help"}, optValue: {"preload", "cwd", "config"}}),
			runs:  []string{"run"},
		},
		"pipx":      {exact: true, long: table(map[option][]string{optCode: {"spec"}, optTells: {"version", "help"}, optValue: {"python", "pip-args", "index-url", "with", "backend"}}), runs: []string{"run"}},
		"lua":       {short: table(map[option][]byte{optCode: []byte("e"), optValue: []byte("l"), optFlag: []byte("iEWv")})},
		"luajit":    {short: table(map[option][]byte{optCode: []byte("eb"), optValue: []byte("lj"), optAttached: []byte("O"), optFlag: []byte("iEv")})},
		"osascript": {short: table(map[option][]byte{optCode: []byte("e"), optValue: []byte("ls")})},
	}
	startupOptions  = []string{"--rcfile", "--init-file"}
	skipsSearchPath = regexp.MustCompile(`^(/|~|\.\.?(/|$))`)
	openFileFolders = []string{"/dev/fd", "/proc/self/fd"}
)

func (s Spot) programHold(name string, call Call) Hold {
	if hold := s.startupHold(name, call); hold.Asks() {
		return hold
	}
	p, ok := call.program()
	if !ok {
		return Hold{}
	}
	words := call.Words
	if call.runByUV() {
		words = call.Wrapper
	}
	downloaded := func(word string) bool { return slices.Contains(call.Downloaded, word) }
	if slices.ContainsFunc(p.code, downloaded) || slices.ContainsFunc(p.code, isWebAddress) || isWebAddress(p.script) {
		if hold := s.hold(HoldDownloadProgram, call.shown(words)); hold.Asks() {
			return hold
		}
	}
	switch {
	case openFile(p.script), p.fromInput && namesUnclearly(p.script) && call.Stdin.Kind >= InputHidden, Unread(p.script) && (strings.HasPrefix(Written(p.script), "<(") || downloaded(p.script)), p.unfinished && call.Args.Kind != InputNone:
		return s.hold(HoldUnreadCommand, call.shown(words))
	case call.Stdin.Kind >= InputHidden && p.fromInput:
		return s.hold(HoldStdinProgram, call.shown(words))
	}
	return Hold{}
}

func (s Spot) startupHold(name string, call Call) Hold {
	args := call.Words[1:]
	var scripts []string
	switch {
	case slices.Contains(sourcers, name):
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		scripts = args[:min(1, len(args))]
	case slices.Contains(shells, name):
		scripts = call.Values.Assigned("BASH_ENV")
		for i, arg := range args[:max(0, len(args)-1)] {
			if slices.Contains(startupOptions, arg) {
				scripts = append(scripts, args[i+1])
			}
		}
	case slices.Contains(folderChangers, name) && len(call.Values.Assigned("CDPATH")) > 0 && !slices.ContainsFunc(args, skipsSearchPath.MatchString):
		return s.hold(HoldUnreadCommand, call.shown(call.Words))
	}
	for _, script := range scripts {
		switch {
		case Unread(script), openFile(script):
			return s.hold(HoldUnreadCommand, call.shown(call.Words))
		case call.Stdin.Kind != InputNone && !NamesFile(script):
			return s.hold(HoldStdinScript, call.shown(call.Words))
		}
	}
	return Hold{}
}

func openFile(name string) bool {
	folder, number := path.Split(path.Clean(FoldName(name)))
	return number != "0" && slices.Contains(openFileFolders, path.Clean(folder))
}

func (c Call) program() (program, bool) {
	if c.runByUV() {
		return program{fromInput: !isWebAddress(c.Words[0]) && !c.scriptOfUV(), script: c.Words[0]}, true
	}
	known, ok := interpreterOf(ProgramKey(c.Words[0]))
	if !ok {
		return program{}, false
	}
	p := known.reads(c.Words[1:])
	p.fromInput = p.fromInput && !slices.Contains(c.Files, p.script)
	return p, p.idle == runsProgram
}

func (c Call) scriptOfUV() bool {
	word := c.Words[0]
	return len(c.Wrapper) > 0 && ProgramKey(c.Wrapper[0]) == "uv" && (slices.Contains(c.Scripts, word) || len(c.Words) == 1 && slices.Contains(c.Files, word))
}

func (c Call) runByUV() bool {
	return len(c.Wrapper) > 0 && ProgramKey(c.Wrapper[0]) == "uv" && (!NamesFile(c.Words[0]) || isWebAddress(c.Words[0]))
}

func isWebAddress(word string) bool {
	address := strings.TrimPrefix(strings.ToLower(opening(word)), "git+")
	return strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")
}

func interpreterOf(name string) (interpreter, bool) {
	name = strings.TrimRight(name, versionMarks)
	if name == "nodejs" {
		name = "node"
	}
	known, ok := interpreters[name]
	return known, ok
}

func (in interpreter) reads(args []string) program {
	var p program
	verbs, known := in.runs, true
	words, takenBack := make([]string, len(args)), 0
	for i, arg := range args {
		words[i] = Written(arg)
		if in.takesBackCheck(words[i]) {
			takenBack = i
		}
	}
	for i := 0; i < len(args); {
		word := words[i]
		if word == "--" {
			i++
			continue
		}
		if word == "-" || !strings.HasPrefix(word, "-") {
			switch {
			case len(p.code) > 0:
				return p
			case slices.Contains(verbs, word):
				verbs = nil
				i++
				continue
			case in.evals != "" && word == in.evals:
				p.code = args[i+1:]
				return p
			}
			p.script = args[i]
			p.fromInput = !NamesFile(args[i])
			return p
		}
		found, width := in.read(words, i)
		for _, option := range found {
			known = known && option.kind != optUnknown && option.kind != optCode
			switch {
			case i < takenBack:
			case known && option.kind == optCheck:
				return program{idle: onlyChecks}
			case known && option.kind == optTells:
				return program{idle: onlyTells}
			}
		}
		if slices.ContainsFunc(found, func(g given) bool { return g.kind == optCode }) {
			p.code = append(p.code, args[i:min(i+width, len(args))]...)
			p.unfinished = i+width > len(args)
		}
		i += width
	}
	p.fromInput = len(p.code) == 0
	return p
}

func (in interpreter) takesBackCheck(word string) bool {
	name, _, _ := strings.Cut(strings.ReplaceAll(word, "_", "-"), "=")
	name, negated := strings.CutPrefix(name, "--no-")
	return negated && slices.Contains([]option{optCheck, optTells}, in.long[name])
}

func Downloader(commands []Call) (string, bool) {
	for _, command := range commands {
		if name := ProgramKey(command.Words[0]); slices.Contains(downloaders, name) {
			return name, true
		}
	}
	return "", false
}
