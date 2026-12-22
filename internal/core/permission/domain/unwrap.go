package domain

import (
	"slices"
	"strings"
)

type Unwrapped struct {
	Commands [][]string
	Scripts  []Script
}

type Script struct {
	Text    string
	AfterCd bool
	Folders []string
}

type option int

const (
	optUnknown option = iota
	optFlag
	optValue
	optAttached
	optSplit
	optLookup
)

type wrapper struct {
	short    map[byte]option
	long     map[string]option
	assigns  bool
	operands int
	verb     string
}

var (
	shells          = []string{"bash", "sh", "zsh", "dash", "ksh", "fish"}
	shellLongValues = []string{"--rcfile", "--init-file", "--emulate"}
	findRunsCommand = []string{"-exec", "-execdir", "-ok", "-okdir"}
	commandWrappers = map[string]wrapper{
		"sudo": {
			short: table(map[option][]byte{optFlag: []byte("AbBEeHiKklnNPSsVv"), optValue: []byte("CDRTUcgprtu")}),
			long: table(map[option][]string{
				optFlag:  {"askpass", "background", "bell", "edit", "help", "list", "login", "non-interactive", "preserve-env", "preserve-groups", "remove-timestamp", "reset-timestamp", "set-home", "shell", "stdin", "validate", "version"},
				optValue: {"chdir", "chroot", "close-from", "command-timeout", "group", "host", "login-class", "other-user", "prompt", "role", "type", "user"},
			}),
			assigns: true,
		},
		"doas": {short: table(map[option][]byte{optFlag: []byte("Lns"), optValue: []byte("Cu")})},
		"env": {
			short: table(map[option][]byte{optFlag: []byte("0iv"), optValue: []byte("CPu"), optSplit: []byte("S")}),
			long: table(map[option][]string{
				optFlag:  {"block-signal", "debug", "default-signal", "ignore-environment", "ignore-signal", "list-signal-handling", "null"},
				optValue: {"chdir", "unset"},
				optSplit: {"split-string"},
			}),
			assigns: true,
		},
		"command": {short: table(map[option][]byte{optFlag: []byte("p"), optLookup: []byte("vV")})},
		"exec":    {short: table(map[option][]byte{optFlag: []byte("cl"), optValue: []byte("a")})},
		"nohup":   {},
		"nice": {
			short: table(map[option][]byte{optValue: []byte("n")}),
			long:  table(map[option][]string{optValue: {"adjustment"}}),
		},
		"time": {
			short: table(map[option][]byte{optFlag: []byte("ahlpqvV"), optValue: []byte("of")}),
			long:  table(map[option][]string{optFlag: {"append", "portability", "quiet", "verbose"}, optValue: {"format", "output"}}),
		},
		"timeout": {
			short:    table(map[option][]byte{optFlag: []byte("fpv"), optValue: []byte("ks")}),
			long:     table(map[option][]string{optFlag: {"foreground", "preserve-status", "verbose"}, optValue: {"kill-after", "signal"}}),
			operands: 1,
		},
		"uv": {
			verb:  "run",
			short: table(map[option][]byte{optFlag: []byte("Uqsv"), optValue: []byte("Ccfipw")}),
			long: table(map[option][]string{
				optFlag:  {"active", "all-extras", "all-groups", "all-packages", "exact", "frozen", "gui-script", "isolated", "locked", "managed-python", "no-config", "no-dev", "no-env-file", "no-project", "no-sync", "offline", "only-dev", "quiet", "refresh", "reinstall", "script", "upgrade", "verbose"},
				optValue: {"cache-dir", "color", "config-file", "default-index", "directory", "env-file", "extra", "find-links", "group", "index", "index-url", "no-extra", "no-group", "only-group", "package", "project", "python", "with", "with-editable", "with-requirements"},
			}),
		},
		"poetry": {verb: "run"},
		"xargs": {
			short: table(map[option][]byte{optFlag: []byte("0oprtx"), optAttached: []byte("eil"), optValue: []byte("EIJLPRSadns")}),
			long: table(map[option][]string{
				optFlag:  {"eof", "exit", "interactive", "max-lines", "no-run-if-empty", "null", "open-tty", "replace", "show-limits", "verbose"},
				optValue: {"arg-file", "delimiter", "max-args", "max-chars", "max-procs", "process-slot-var"},
			}),
		},
	}
)

func table[K comparable](kinds map[option][]K) map[K]option {
	out := map[K]option{}
	for kind, keys := range kinds {
		for _, k := range keys {
			out[k] = kind
		}
	}
	return out
}

func Unwrap(words []string) Unwrapped {
	u := unwrapper{words: words, seen: map[span]bool{}}
	u.command(0, len(words))
	return u.out
}

type span struct {
	wrapper    string
	start, end int
}

type unwrapper struct {
	words []string
	seen  map[span]bool
	out   Unwrapped
	open  bool
}

func LeavesCommandOpen(words []string) bool {
	u := unwrapper{words: words, seen: map[span]bool{}}
	u.command(0, len(words))
	return u.open
}

func (u *unwrapper) first(s span) bool {
	if u.seen[s] {
		return false
	}
	u.seen[s] = true
	return true
}

func (u *unwrapper) command(start, end int) {
	if start >= end || !u.first(span{start: start, end: end}) {
		return
	}
	u.out.Commands = append(u.out.Commands, u.words[start:end])
	name := ProgramKey(u.words[start])
	switch {
	case name == "eval":
		u.open = true
		u.script(Script{Text: strings.Join(u.words[start+1:end], " ")})
	case name == "find":
		u.open = true
		u.find(start+1, end)
	case slices.Contains(shells, name):
		u.open = true
		u.shell(start+1, end)
	default:
		w, ok := commandWrappers[name]
		if !ok {
			return
		}
		if w.verb != "" {
			at := slices.Index(u.words[start+1:end], w.verb)
			if at < 0 {
				return
			}
			start += at + 1
		}
		u.wrapped(name, w, start+1, end)
	}
}

func (u *unwrapper) script(s Script) {
	if strings.TrimSpace(s.Text) != "" {
		u.out.Scripts = append(u.out.Scripts, s)
	}
}

func (u *unwrapper) wrapped(name string, w wrapper, i, end int) {
	if !u.first(span{wrapper: name, start: i, end: end}) {
		return
	}
	for i < end {
		word := u.words[i]
		if word == "--" {
			i++
			break
		}
		if len(word) < 2 || word[0] != '-' {
			break
		}
		kind, width, value := u.option(w, i, end)
		switch kind {
		case optLookup:
			return
		case optSplit:
			u.open = true
			u.script(Script{Text: strings.Join(append([]string{name, value}, u.words[min(i+width, end):end]...), " ")})
			return
		case optUnknown:
			u.wrapped(name, w, i+2, end)
		}
		i += width
	}
	for w.assigns && i < end && strings.IndexByte(u.words[i], '=') > 0 {
		i++
	}
	if i+w.operands >= end && w.verb == "" {
		u.open = true
	}
	u.command(i+w.operands, end)
}

func (u *unwrapper) option(w wrapper, i, end int) (option, int, string) {
	word := u.words[i]
	if name, ok := strings.CutPrefix(word, "--"); ok {
		name, value, attached := strings.Cut(name, "=")
		kind := w.long[name]
		switch {
		case attached && kind == optUnknown:
			return optFlag, 1, ""
		case attached:
			return kind, 1, value
		case kind == optValue || kind == optSplit:
			return kind, 2, u.at(i+1, end)
		}
		return kind, 1, ""
	}
	for j := 1; j < len(word); j++ {
		switch kind := w.short[word[j]]; kind {
		case optFlag:
			continue
		case optAttached:
			return optFlag, 1, ""
		case optValue, optSplit:
			if j+1 < len(word) {
				return kind, 1, word[j+1:]
			}
			return kind, 2, u.at(i+1, end)
		default:
			return kind, 1, ""
		}
	}
	return optFlag, 1, ""
}

func (u *unwrapper) at(i, end int) string {
	if i < end {
		return u.words[i]
	}
	return ""
}

func (u *unwrapper) shell(i, end int) {
	command := false
	for ; i < end; i++ {
		word := u.words[i]
		if word == "--" || word == "-" {
			i++
			break
		}
		if strings.HasPrefix(word, "--") {
			if slices.Contains(shellLongValues, word) {
				i++
			}
			continue
		}
		if len(word) < 2 || (word[0] != '-' && word[0] != '+') {
			break
		}
		for _, letter := range word[1:] {
			switch letter {
			case 'c':
				command = true
			case 'o', 'O':
				i++
			}
		}
	}
	if command && i < end {
		u.script(Script{Text: u.words[i]})
	}
}

func (u *unwrapper) find(i, end int) {
	for ; i < end; i++ {
		if !slices.Contains(findRunsCommand, u.words[i]) {
			continue
		}
		start := i + 1
		for i = start; i < end && !execCloses(u.words, start, i); i++ {
		}
		u.command(start, i)
	}
}

func execCloses(words []string, start, i int) bool {
	return words[i] == ";" || (words[i] == "+" && i > start && words[i-1] == "{}")
}

func programName(word string) string {
	if name := word[strings.LastIndexByte(word, '/')+1:]; name != "" {
		return name
	}
	return word
}

func Shells() []string {
	return slices.Clone(shells)
}
