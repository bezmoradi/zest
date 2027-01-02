package domain

import (
	"slices"
	"strings"
)

type Reached struct {
	Commands []Call
	Scripts  []Script
	Unseen   bool
}

const (
	zshLookup    = "="
	xargsProgram = "xargs"

	shellEmulates = "--emulate"
	shellStartup  = "BASH_ENV"

	shownPerStep = 8
	runEnds      = ";"
)

var (
	lineReaders       = []string{"mapfile", "readarray"}
	shells            = []string{"bash", "sh", "zsh", "dash", "ash", "hush", "ksh", "fish", "csh", "tcsh"}
	shellTells        = []string{"--version", "--help"}
	shellStartups     = []string{"--rcfile", "--init-file"}
	shellLongTexts    = []string{"--command", "--init-command"}
	sourcers          = []string{"source", "."}
	findRunsCommand   = []string{"-exec", "-execdir", "-ok", "-okdir"}
	foreachOptions    = []string{"--quiet", "-q", "--recursive"}
	desktopVerbs      = map[string]string{"copy": "cp", "move": "mv", "remove": "rm", "trash": "trash"}
	completionOptions = options{short: table(map[option][]byte{optFlag: []byte("abcdefgjksuv"), optValue: []byte("AFGPSVXo"), optCode: []byte("W"), optScript: []byte("C")})}
	lineOptions       = options{short: table(map[option][]byte{optFlag: []byte("t"), optValue: []byte("dnOsuc"), optScript: []byte("C")})}
)

func Reach(effort *Effort, call Call) Reached {
	u := unwrapper{effort: effort, seen: map[span]bool{}}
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
	awaits   bool
	operands int
	start    int
	end      int
	fed      bool
	replaced string
	guess    bool
	shell    bool
}

type unwrapper struct {
	effort *Effort
	seen   map[span]bool
	out    Reached
	open   bool

	guesses bool
}

func leavesCommandOpen(words []string) bool {
	u := unwrapper{seen: map[span]bool{}}
	u.command(Call{Words: words}, 0)
	return u.open
}

func (u *unwrapper) first(name string, w wrapper, awaits bool, call Call, start, i int) bool {
	if !u.effort.Spend(1 + len(call.Replaced)) {
		return false
	}
	s := span{
		wrapper: name, awaits: awaits, operands: w.operands, start: start + i, end: start + len(call.Words),
		fed: call.Args.Given, replaced: strings.Join(call.Replaced, "\n"), guess: u.guesses, shell: w.startsShell,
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

func (u *unwrapper) pays(words []string) bool {
	size := len(words)
	for _, word := range words {
		size += len(word)
	}
	return u.effort.Spend(1 + size/shownPerStep)
}

func (c Call) script(words ...string) Script {
	s := Script{Depth: c.Depth + 1, Stdin: c.Stdin, Args: c.Args, Replaced: c.Replaced, Functions: c.Functions}
	texts := make([]string, len(words))
	for i, word := range words {
		texts[i] = Spelled(word)
		s.Unread = s.Unread || Unread(word)
	}
	s.Text = strings.Join(texts, " ")
	return s
}

func (c Call) replaces(text string) Call {
	if text != "" {
		c.Replaced = append(slices.Clone(c.Replaced), text)
	}
	return c
}

func (c Call) withInputWords(effort *Effort) []Call {
	text := quotesOut.Replace(c.Args.Text)
	runs := [][]string{strings.Fields(text)}
	switch {
	case len(c.Replaced) > 0:
		runs = nil
		for line := range strings.Lines(text) {
			runs = append(runs, []string{strings.TrimSpace(line)})
		}
	case c.OneByOne:
		runs = slices.Collect(slices.Chunk(runs[0], 1))
	}
	size := 0
	for _, word := range c.Words {
		size += len(runs) * (shownPerStep + len(word))
		for _, replaced := range c.Replaced {
			size += strings.Count(word, replaced) * len(text)
		}
	}
	if !effort.Spend(1 + size/shownPerStep) {
		return nil
	}
	out := make([]Call, len(runs))
	for i, added := range runs {
		out[i] = c
		out[i].Replaced, out[i].Args = nil, Input{}
		if len(c.Replaced) == 0 {
			out[i].Words = slices.Concat(c.Words, added)
			continue
		}
		out[i].Words = make([]string, len(c.Words))
		for j, word := range c.Words {
			for _, replaced := range c.Replaced {
				word = strings.ReplaceAll(word, replaced, added[0])
			}
			out[i].Words[j] = word
		}
	}
	return out
}

func (c Call) marked(effort *Effort) Call {
	if len(c.Replaced) == 0 || !effort.Spend(len(c.Words)*len(c.Replaced)) {
		return c
	}
	c.Words = slices.Clone(c.Words)
	for i, word := range c.Words {
		if !Unread(word) && slices.ContainsFunc(c.Replaced, func(replaced string) bool { return strings.Contains(word, replaced) }) {
			c.Words[i] = AddedWord(word)
		}
	}
	return c
}

func (u *unwrapper) command(call Call, start int) {
	if len(call.Words) == 0 {
		u.out.Unseen = u.out.Unseen || call.Args.unseen()
		return
	}
	if !u.first("", wrapper{}, false, call, start, 0) {
		return
	}
	u.out.Commands = append(u.out.Commands, call.marked(u.effort))
	name := ProgramKey(call.Words[0])
	inner := call
	switch {
	case name == "eval":
		u.open = true
		if !call.Read && u.pays(call.Words) {
			u.script(inner.script(call.Words[1:]...))
		}
	case name == "trap":
		u.open = true
		if !call.Read {
			u.script(inner.script(ReadTrap(call.Words)))
		}
	case name == "compgen":
		given := completionOptions.arguments(call.Words[1:])
		u.script(inner.script(given.last(optScript)))
		for _, words := range given.values(optCode) {
			u.script(inner.script(ExpandedText(words)))
		}
	case name == "jobs":
		if at := slices.Index(call.Words, "-x"); at > 0 {
			u.command(inner.from(at+1), start+at+1)
		}
	case desktopCommand(call.Words) != "":
		u.command(call.onDesktop(), start+1)
	case slices.Contains(sourcers, name):
		u.sources(call)
	case slices.Contains(lineReaders, name):
		u.script(inner.script(lineOptions.arguments(call.Words[1:]).last(optScript)))
	case slices.Contains(followsNone, name):
		u.open = true
	case name == "find":
		u.open = true
		u.find(inner, start)
	case slices.Contains(fdPrograms, name):
		u.open = true
		u.fd(inner, start)
	case name == "git":
		u.git(inner, start)
	case slices.Contains(shells, name):
		u.open = true
		u.shell(name, inner)
	default:
		w, ok := commandWrappers[name]
		if !ok {
			return
		}
		if name == xargsProgram {
			inner.Args, inner.Stdin, inner.OneByOne = call.Stdin, Input{}, false
			inner.Args.Given = true
		}
		if w.mayLackOperand && strings.HasPrefix(wordAt(call.Words, 1), optionMark) {
			w.operands, w.trailing = 0, false
		}
		known := len(u.out.Commands)
		u.wrapped(name, w, inner, start, 1, w.verb != "")
		u.out.Unseen = u.out.Unseen || name == xargsProgram && len(u.out.Commands) == known && call.Args.unseen()
	}
}

func (u *unwrapper) sources(call Call) {
	args := call.Words[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	u.out.Unseen = u.out.Unseen || len(args) > 0 && (Unread(args[0]) || call.Stdin.Given && !namesFile(args[0]))
}

func ReadTrap(words []string) string {
	args := words[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) < 2 || strings.HasPrefix(args[0], optionMark) {
		return ""
	}
	return args[0]
}

func ExpandedText(text string) string {
	return `: "` + text + `"`
}

func (u *unwrapper) script(s Script) {
	if strings.TrimSpace(s.Text) != "" {
		u.out.Scripts = append(u.out.Scripts, s)
	}
}

func (u *unwrapper) wrapped(name string, w wrapper, call Call, start, i int, awaitsVerb bool) {
	words, asWritten := call.Words, false
	if !u.first(name, w, awaitsVerb, call, start, i) {
		return
	}
	for i < len(words) {
		word := words[i]
		if word == optionMark && w.dash {
			i++
			continue
		}
		if len(word) < 2 || word[0] != '-' {
			if !awaitsVerb {
				break
			}
			if word != w.verb {
				return
			}
			awaitsVerb = false
			i++
			continue
		}
		if word == "--" {
			i++
			break
		}
		if !u.effort.Spend(1) {
			return
		}
		found, width := w.read(words, i)
		before, guesses := call, false
		for _, option := range found {
			switch option.kind {
			case optLookup:
				return
			case optSplit:
				u.open = true
				if !u.pays(words) {
					return
				}
				u.script(call.script(append([]string{name, option.value}, words[min(i+width, len(words)):]...)...))
				return
			case optReplace:
				call = call.replaces(option.value)
			case optScript:
				u.open = true
				w.startsShell = false
				u.script(call.script(option.value))
			case optPasses:
				asWritten = true
			case optJoins:
				w.joins = true
			case optEach:
				call.OneByOne = option.value == "1"
			case optUnknown:
				guesses = true
			}
		}
		if guesses {
			if width == 1 {
				before = call
			}
			u.wrapped(name, w, before, start, i+1, awaitsVerb)
			u.wrapped(name, w, call, start, i+2, awaitsVerb)
			return
		}
		i += width
	}
	if awaitsVerb {
		u.open = true
		return
	}
	if w.dash && wordAt(words, i) == optionMark {
		i++
	}
	for w.assigns && i < len(words) && strings.IndexByte(words[i], '=') > 0 {
		u.out.Unseen = u.out.Unseen || hidesText(StartupFile(words[i]))
		i++
	}
	if w.operands > 0 && Unread(wordAt(words, i)) {
		u.mayBeOption(name, w, call, start, i)
	}
	i += w.operands
	if w.startsShell && i >= len(words) {
		u.out.Unseen = u.out.Unseen || call.Args.unseen()
		call.Words = []string{defaultShell}
		u.command(call, start+i)
		return
	}
	open := i >= len(words) && (w.verb == "" || w.operands > 0)
	u.open = u.open || i >= len(words)
	u.out.Unseen = u.out.Unseen || open && name != xargsProgram && call.Args.unseen()
	rest := call.from(i)
	switch {
	case open:
		return
	case w.trailing && strings.HasPrefix(wordAt(words, i), optionMark):
		u.open = true
		w.operands, w.trailing = 0, false
		u.wrapped(name, w, call, start, i, false)
		return
	case w.joins && !asWritten && len(rest.Words) > 0 && needsShell(rest.Words):
		if u.pays(rest.Words) {
			u.script(call.script(rest.Words...))
		}
		return
	}
	u.command(rest, start+i)
	if name == xargsProgram && !open && call.Args.Text != "" && u.effort.Spend(1+len(call.Args.Text)/shownPerStep) {
		seen := u.seen
		for _, run := range call.from(i).withInputWords(u.effort) {
			u.seen = map[span]bool{}
			u.command(run, start+i)
		}
		u.seen = seen
	}
}

func (u *unwrapper) mayBeOption(name string, w wrapper, call Call, start, i int) {
	w.startsShell = w.startsShell && !w.mayLackOperand && mayHoldOptions(call.Words[i])
	guesses := u.guesses
	u.guesses = true
	defer func() { u.guesses = guesses }()
	for width := 1; width <= 2; width++ {
		at := len(u.out.Commands)
		u.wrapped(name, w, call, start, i+width, false)
		readable := slices.DeleteFunc(u.out.Commands[at:], func(c Call) bool { return Unread(c.Words[0]) })
		u.out.Commands = u.out.Commands[:at+len(readable)]
	}
}

func needsShell(words []string) bool {
	return strings.Contains(words[0], "=") || slices.ContainsFunc(words, func(word string) bool { return !Unread(word) && !PlainWord(word) })
}
