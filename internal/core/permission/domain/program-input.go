package domain

import (
	"slices"
	"strings"
)

type interpreter struct {
	options

	runs  []string
	evals string
}

type program struct {
	fromInput bool
	code      []string
	script    string

	unfinished bool
}

var (
	interpreters = map[string]interpreter{
		"python": {short: table(map[option][]byte{optCode: []byte("cm"), optValue: []byte("WX")})},
		"node": {
			exact: true,
			short: table(map[option][]byte{optCode: []byte("ep"), optValue: []byte("rC")}),
			long: table(map[option][]string{
				optCode: {"eval", "print", "run", "test"},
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
		"perl": {short: table(map[option][]byte{optCode: []byte("eE"), optValue: []byte("IMm")})},
		"ruby": {short: table(map[option][]byte{optCode: []byte("e"), optValue: []byte("ICEr")})},
		"php": {
			exact: true,
			short: table(map[option][]byte{optCode: []byte("rBREFSf"), optValue: []byte("dcz")}),
			long:  table(map[option][]string{optCode: {"run", "file", "server"}, optValue: {"define", "php-ini"}}),
		},
		"deno": {exact: true, long: table(map[option][]string{optCode: {"version", "help"}}), runs: []string{"run", "serve", "test", "bench"}, evals: "eval"},
		"bun": {
			exact: true,
			short: table(map[option][]byte{optCode: []byte("ep"), optValue: []byte("rc")}),
			long:  table(map[option][]string{optCode: {"eval", "print", "version", "help"}, optValue: {"preload", "cwd", "config"}}),
			runs:  []string{"run"},
		},
		"pipx":      {exact: true, long: table(map[option][]string{optCode: {"spec"}, optValue: {"python", "pip-args", "index-url", "with", "backend"}}), runs: []string{"run"}},
		"osascript": {short: table(map[option][]byte{optCode: []byte("e"), optValue: []byte("ls")})},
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
	case openFile(p.script), Unread(p.script) && (spellsInput(p.script) && call.Stdin.Kind >= InputHidden || strings.HasPrefix(Written(p.script), "<(") || downloaded(p.script)), p.unfinished && call.Args.Kind != InputNone:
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
	words := make([]string, len(args))
	for i, arg := range args {
		words[i] = Written(arg)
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
			case slices.Contains(runs, word):
				runs = nil
				i++
				continue
			case in.evals != "" && word == in.evals:
				p.code = args[i+1:]
				return p
			}
			p.script = args[i]
			p.fromInput = slices.Contains(stdinNames, word)
			return p
		}
		found, width := in.read(words, i)
		if slices.ContainsFunc(found, func(g given) bool { return g.kind == optCode }) {
			p.code = append(p.code, args[i:min(i+width, len(args))]...)
			p.unfinished = i+width > len(args)
		}
		i += width
	}
	p.fromInput = len(p.code) == 0
	return p
}

func Downloader(commands []Call) (string, bool) {
	for _, command := range commands {
		if name := ProgramKey(command.Words[0]); slices.Contains(downloaders, name) {
			return name, true
		}
	}
	return "", false
}
