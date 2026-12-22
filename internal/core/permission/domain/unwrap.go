package domain

import (
	"cmp"
	"path"
	"slices"
	"strings"
)

type Reached struct {
	Commands []Call
	Scripts  []Script
}

type Script struct {
	Context

	Text string
}

const (
	replaceLetter = 'i'
	callbackFlag  = "-C"
)

type option int

const (
	optUnknown option = iota
	optFlag
	optValue
	optAttached
	optSplit
	optLookup
	optFolder
	optReplace
)

type wrapper struct {
	short    map[byte]option
	long     map[string]option
	assigns  bool
	operands int
	verb     string
}

var (
	lineReaders     = []string{"mapfile", "readarray"}
	shells          = []string{"bash", "sh", "zsh", "dash", "ksh", "fish", "csh", "tcsh"}
	foreignShells   = []string{"fish", "csh", "tcsh"}
	shellLongValues = []string{"--rcfile", "--init-file", "--emulate"}
	shellLongTexts  = []string{"--command", "--init-command"}
	findRunsCommand = []string{"-exec", "-execdir", "-ok", "-okdir"}

	findRunsInFolder = []string{"-execdir", "-okdir"}

	commandWrappers = map[string]wrapper{
		"sudo": {
			short: table(map[option][]byte{optFlag: []byte("AbBEeHiKklnNPSsVv"), optValue: []byte("CRTUcgprtu"), optFolder: []byte("D")}),
			long: table(map[option][]string{
				optFlag:   {"askpass", "background", "bell", "edit", "help", "list", "login", "non-interactive", "preserve-env", "preserve-groups", "remove-timestamp", "reset-timestamp", "set-home", "shell", "stdin", "validate", "version"},
				optFolder: {"chdir"},
				optValue:  {"chroot", "close-from", "command-timeout", "group", "host", "login-class", "other-user", "prompt", "role", "type", "user"},
			}),
			assigns: true,
		},
		"doas": {short: table(map[option][]byte{optFlag: []byte("Lns"), optValue: []byte("Cu")})},
		"env": {
			short: table(map[option][]byte{optFlag: []byte("0iv"), optValue: []byte("Pu"), optFolder: []byte("C"), optSplit: []byte("S")}),
			long: table(map[option][]string{
				optFlag:   {"block-signal", "debug", "default-signal", "ignore-environment", "ignore-signal", "list-signal-handling", "null"},
				optValue:  {"unset"},
				optFolder: {"chdir"},
				optSplit:  {"split-string"},
			}),
			assigns: true,
		},
		"builtin": {},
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
				optFlag:   {"active", "all-extras", "all-groups", "all-packages", "exact", "frozen", "gui-script", "isolated", "locked", "managed-python", "no-config", "no-dev", "no-env-file", "no-project", "no-sync", "offline", "only-dev", "quiet", "refresh", "reinstall", "script", "upgrade", "verbose"},
				optValue:  {"cache-dir", "color", "config-file", "default-index", "env-file", "extra", "find-links", "group", "index", "index-url", "no-extra", "no-group", "only-group", "package", "project", "python", "with", "with-editable", "with-requirements"},
				optFolder: {"directory"},
			}),
		},
		"poetry": {
			verb:  "run",
			short: table(map[option][]byte{optFlag: []byte("nqv"), optValue: []byte("P"), optFolder: []byte("C")}),
			long: table(map[option][]string{
				optFlag:   {"ansi", "no-ansi", "no-cache", "no-interaction", "no-plugins", "quiet", "verbose"},
				optValue:  {"project"},
				optFolder: {"directory"},
			}),
		},
		"xargs": {
			short: table(map[option][]byte{optFlag: []byte("0oprtx"), optAttached: []byte("eil"), optValue: []byte("ELPRSadns"), optReplace: []byte("IJ")}),
			long: table(map[option][]string{
				optFlag:    {"eof", "exit", "interactive", "max-lines", "no-run-if-empty", "null", "open-tty", "show-limits", "verbose"},
				optReplace: {"replace"},
				optValue:   {"arg-file", "delimiter", "max-args", "max-chars", "max-procs", "process-slot-var"},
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

func Reach(call Call) Reached {
	u := unwrapper{seen: map[span]bool{}}
	u.command(call, 0)
	return u.out
}

func (r Reached) Words() [][]string {
	out := make([][]string, len(r.Commands))
	for i, command := range r.Commands {
		out[i] = command.Words
	}
	return out
}

type span struct {
	wrapper  string
	start    int
	end      int
	afterCd  bool
	fed      bool
	replaced string
}

type unwrapper struct {
	seen map[span]bool
	out  Reached
	open bool
}

func LeavesCommandOpen(words []string) bool {
	u := unwrapper{seen: map[span]bool{}}
	u.command(Call{Words: words}, 0)
	return u.open
}

func (u *unwrapper) first(wrapper string, call Call, start, i int) bool {
	s := span{
		wrapper: wrapper, start: start + i, end: start + len(call.Words),
		afterCd: call.AfterCd, fed: call.Args.Kind != InputNone, replaced: strings.Join(call.Replaced, "\n"),
	}
	if u.seen[s] {
		return false
	}
	u.seen[s] = true
	return true
}

func (c Call) from(i int) Call {
	c.Words = c.Words[min(i, len(c.Words)):]
	return c
}

func (c Call) script(text string) Script {
	return Script{Text: text, Context: c.Context}
}

func (c Call) replaces(text string) Call {
	if text != "" {
		c.Replaced = append(slices.Clone(c.Replaced), text)
		c.Context = c.Holding(ReplacedValues, c.Args)
	}
	return c
}

func (c Call) marked() Call {
	if len(c.Replaced) == 0 {
		return c
	}
	c.Words = slices.Clone(c.Words)
	for i, word := range c.Words {
		if Unread(word) || !c.HoldsReplaced(word) {
			continue
		}
		c.Words[i] = UnreadWord(word)
		if c.Args.Kind == InputDownload {
			c.Downloaded = append(slices.Clone(c.Downloaded), c.Words[i])
		}
	}
	return c
}

func (u *unwrapper) command(call Call, start int) {
	if len(call.Words) == 0 || !u.first("", call, start, 0) {
		return
	}
	at := len(u.out.Commands)
	u.out.Commands = append(u.out.Commands, call.marked())
	name := ProgramKey(call.Words[0])
	inner := call
	inner.Wrapper = call.Words
	switch {
	case name == "eval":
		u.open = true
		u.script(inner.script(strings.Join(call.Words[1:], " ")))
	case name == "trap":
		u.open = true
		u.script(inner.script(TrapText(call.Words)))
	case slices.Contains(lineReaders, name):
		if at := slices.Index(call.Words, callbackFlag); at > 0 {
			u.script(inner.script(wordAt(call.Words, at+1)))
		}
	case name == "find":
		u.open = true
		u.find(inner, start)
	case slices.Contains(shells, name):
		u.open = true
		u.shell(name, inner)
	default:
		w, ok := commandWrappers[name]
		if !ok {
			return
		}
		i := 1
		if w.verb != "" {
			verb := slices.Index(call.Words, w.verb)
			if verb < 0 {
				return
			}
			inner.AfterCd = inner.AfterCd || w.changesFolder(call.Words[1:verb])
			i = verb + 1
		}
		if name == "xargs" {
			inner.Args, inner.Stdin = call.Stdin.Or(Origin{Kind: InputHidden}), Origin{}
		}
		u.out.Commands[at].Open = u.wrapped(name, w, inner, start, i)
	}
}

func (w wrapper) changesFolder(words []string) bool {
	return len(w.folders(words)) > 0
}

func (w wrapper) folders(words []string) []string {
	var out []string
	for i := range words {
		if len(words[i]) < 2 || words[i][0] != '-' {
			continue
		}
		if kind, _, value := w.option(words, i); kind == optFolder {
			out = append(out, value)
		}
	}
	return out
}

func FoldersEntered(call Call) []string {
	var out []string
	for _, command := range Reach(call).Commands {
		name := ProgramKey(command.Words[0])
		switch w, wraps := commandWrappers[name]; {
		case wraps:
			out = append(out, w.folders(command.Words[1:])...)
		case name == "git":
			out = append(out, gitFolders(command.Words[1:])...)
		case name == "find" && slices.ContainsFunc(command.Words, func(a string) bool { return slices.Contains(findRunsInFolder, a) }):
			for _, start := range readFind(command.Words[1:]).starts {
				out = append(out, start)
				if !Unread(start) {
					out = append(out, path.Dir(start))
				}
			}
		}
	}
	return out
}

func TrapText(words []string) string {
	args := words[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) < 2 || strings.HasPrefix(args[0], "-") {
		return ""
	}
	return args[0]
}

func (u *unwrapper) script(s Script) {
	if strings.TrimSpace(s.Text) != "" {
		u.out.Scripts = append(u.out.Scripts, s)
	}
}

func (u *unwrapper) wrapped(name string, w wrapper, call Call, start, i int) bool {
	words := call.Words
	if !u.first(name, call, start, i) {
		return false
	}
	for i < len(words) {
		word := words[i]
		if word == "--" {
			i++
			break
		}
		if len(word) < 2 || word[0] != '-' {
			break
		}
		kind, width, value := w.option(words, i)
		switch kind {
		case optLookup:
			return false
		case optSplit:
			u.open = true
			u.script(call.script(strings.Join(append([]string{name, value}, words[min(i+width, len(words)):]...), " ")))
			return false
		case optFolder:
			call.AfterCd = true
		case optReplace:
			call = call.replaces(value)
		case optUnknown:
			u.wrapped(name, w, call, start, i+2)
		}
		i += width
	}
	for w.assigns && i < len(words) && strings.IndexByte(words[i], '=') > 0 {
		i++
	}
	open := i+w.operands >= len(words) && w.verb == ""
	u.open = u.open || open
	u.command(call.from(i+w.operands), start+i+w.operands)
	return open
}

func (w wrapper) option(words []string, i int) (option, int, string) {
	word := words[i]
	if name, ok := strings.CutPrefix(word, "--"); ok {
		name, value, attached := strings.Cut(name, "=")
		kind := w.long[name]
		switch {
		case kind == optReplace && value == "":
			return kind, 1, foundPath
		case attached && kind == optUnknown:
			return optFlag, 1, ""
		case attached:
			return kind, 1, value
		case kind == optValue || kind == optSplit || kind == optFolder:
			return kind, 2, wordAt(words, i+1)
		}
		return kind, 1, ""
	}
	for j := 1; j < len(word); j++ {
		rest := word[j+1:]
		switch kind := w.short[word[j]]; kind {
		case optFlag:
			continue
		case optAttached:
			if word[j] == replaceLetter {
				return optReplace, 1, cmp.Or(rest, foundPath)
			}
			return optFlag, 1, ""
		case optValue, optSplit, optFolder, optReplace:
			if rest != "" {
				return kind, 1, rest
			}
			return kind, 2, wordAt(words, i+1)
		default:
			return kind, 1, ""
		}
	}
	return optFlag, 1, ""
}

func wordAt(words []string, i int) string {
	if i < len(words) {
		return words[i]
	}
	return ""
}

func (u *unwrapper) shell(name string, call Call) {
	words := call.Words
	command := false
	i := 1
	for ; i < len(words); i++ {
		word := words[i]
		if word == "--" || word == "-" {
			i++
			break
		}
		if strings.HasPrefix(word, "--") {
			option, text, attached := strings.Cut(word, "=")
			switch {
			case slices.Contains(shellLongTexts, option) && attached:
				u.script(call.script(text))
			case slices.Contains(shellLongTexts, option):
				i++
				u.script(call.script(wordAt(words, i)))
			case slices.Contains(shellLongValues, word):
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
			case 'C':
				if name == "fish" {
					i++
					u.script(call.script(wordAt(words, i)))
				}
			}
		}
	}
	if !command {
		return
	}
	if i >= len(words) {
		u.out.Commands[len(u.out.Commands)-1].Open = true
		return
	}
	call.Context = call.Holding(PositionalValues, call.origin(words[i+1:]))
	u.script(call.script(words[i]))
}

func (c Call) origin(words []string) Origin {
	out := c.Args
	for _, word := range words {
		switch {
		case slices.Contains(c.Downloaded, word):
			out = out.Or(Origin{Kind: InputDownload})
		case Unread(word):
			out = out.Or(Origin{Kind: InputHidden})
		}
	}
	return out
}

func (u *unwrapper) find(call Call, start int) {
	words := call.Words
	for i := 1; i < len(words); i++ {
		if !slices.Contains(findRunsCommand, words[i]) {
			continue
		}
		inner := call
		inner.Found = true
		inner.AfterCd = call.AfterCd || slices.Contains(findRunsInFolder, words[i])
		from := i + 1
		i = execEnd(words, from)
		inner.Words = words[from:i]
		u.command(inner, start+from)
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
