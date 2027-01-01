package domain

import (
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

	Text    string
	Written string
	Unread  bool
}

const (
	zshLookup       = "="
	lastStageOption = "lastpipe"
	xargsProgram    = "xargs"
	loneDash        = "-"
	shownPerStep    = 8
	checkLetters    = "-enuvx"
	gitShell        = "sh"
)

var (
	homeSpellings     = []string{"~", "$HOME", "${HOME}"}
	inputQuotes       = strings.NewReplacer(`"`, "", "'", "", `\`, "")
	exitSignals       = []string{"EXIT", "SIGEXIT", "0"}
	trapOptions       = []string{"errtrace", "extdebug", "functrace"}
	shellSettings     = []string{"BASHOPTS", "SHELLOPTS"}
	lineReaders       = []string{"mapfile", "readarray"}
	shells            = []string{"bash", "sh", "zsh", "dash", "ash", "hush", "ksh", "fish", "csh", "tcsh"}
	checkingShells    = []string{"bash", "sh", "zsh"}
	shellTells        = []string{"--version", "--help"}
	foreignShells     = []string{"fish", "csh", "tcsh"}
	lastStageStays    = []string{"zsh", "ksh"}
	declaringShells   = map[string][]string{"local": {"", "ash", "bash", "dash", "hush", "sh", "zsh"}, "declare": {"", "bash", "zsh"}, "typeset": {"", "bash", "zsh"}}
	shellLongValues   = []string{"--rcfile", "--init-file", "--emulate"}
	shellLongTexts    = []string{"--command", "--init-command"}
	completionOptions = options{short: table(map[option][]byte{optFlag: []byte("abcdefgjksuv"), optValue: []byte("AFGPSVXo"), optCode: []byte("W"), optScript: []byte("C")})}
	lineOptions       = options{short: table(map[option][]byte{optFlag: []byte("t"), optValue: []byte("dnOsuc"), optScript: []byte("C")})}
	findRunsCommand   = []string{"-exec", "-execdir", "-ok", "-okdir"}

	foreachOptions = []string{"--quiet", "-q", "--recursive"}

	findRunsInFolder = []string{"-execdir", "-okdir"}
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
	place    string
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

func LeavesCommandOpen(words []string) bool {
	u := unwrapper{seen: map[span]bool{}}
	u.command(Call{Words: words}, 0)
	return u.open
}

func (u *unwrapper) first(name string, w wrapper, awaits bool, call Call, start, i int) bool {
	if !u.effort.Spend(1 + len(call.Folders) + len(call.Replaced)) {
		return false
	}
	s := span{
		wrapper: name, awaits: awaits, operands: w.operands, start: start + i, end: start + len(call.Words),
		place: call.Key(), fed: call.Args.Kind != InputNone, replaced: strings.Join(call.Replaced, "\n"), guess: u.guesses, shell: w.startsShell,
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
	s := Script{Context: c.Context}
	s.Depth++
	texts, written := make([]string, len(words)), make([]string, len(words))
	for i, word := range words {
		texts[i], written[i] = Spelled(word), Written(word)
		s.Unread = s.Unread || Unread(word)
	}
	s.Text, s.Written = strings.Join(texts, " "), strings.Join(written, " ")
	return s
}

func (c Context) DeclaresLocals(command string) bool {
	return slices.Contains(declaringShells[command], c.Shell)
}

func (c Call) replaces(text string) Call {
	if text != "" {
		c.Replaced = append(slices.Clone(c.Replaced), text)
		c.Context = c.Holding(ReplacedValues, c.Args)
	}
	return c
}

func (c Call) withInputWords(effort *Effort) []Call {
	text := inputQuotes.Replace(c.Args.Text)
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
		out[i].Replaced, out[i].Args = nil, Origin{}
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
		if Unread(word) || !c.HoldsReplaced(word) {
			continue
		}
		c.Words[i] = AddedWord(word)
		if c.Args.Kind == InputDownload {
			c.Downloaded = append(slices.Clone(c.Downloaded), c.Words[i])
		}
	}
	return c
}

func RunsNext(program string) bool {
	name := ProgramKey(program)
	_, wraps := commandWrappers[name]
	return wraps || name == "git"
}

func (c Call) withSettledProgram() Call {
	program, settled := c.Settled[wordAt(c.Words, 0)]
	if !settled || !PlainWord(program) || strings.HasPrefix(program, loneDash) || strings.Contains(program, "=") {
		return c
	}
	c.Words = append([]string{program}, c.Words[1:]...)
	return c
}

func (u *unwrapper) command(call Call, start int) {
	call = call.withSettledProgram()
	if len(call.Words) == 0 || !u.first("", wrapper{}, false, call, start, 0) {
		return
	}
	at := len(u.out.Commands)
	u.out.Commands = append(u.out.Commands, call.marked(u.effort))
	name := ProgramKey(call.Words[0])
	inner := call
	inner.Wrapper = call.Words
	switch {
	case name == "eval":
		u.open = true
		if !call.Read && u.pays(call.Words) {
			u.script(inner.script(call.Words[1:]...))
		}
	case name == "trap":
		u.open = true
		if !call.Read {
			text, _ := ReadTrap(call.Words)
			u.script(inner.script(text))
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
		u.out.Commands[at].Open = u.git(inner, start)
	case slices.Contains(shells, name):
		u.open = true
		u.shell(name, inner)
	default:
		w, ok := commandWrappers[name]
		if !ok {
			return
		}
		if name == xargsProgram {
			inner.Args, inner.Stdin, inner.OneByOne = call.Stdin, Origin{}, false
			inner.Args.Kind = max(inner.Args.Kind, InputHidden)
			inner.Settled = nil
		}
		if w.mayLackOperand && strings.HasPrefix(wordAt(call.Words, 1), loneDash) {
			w.operands, w.trailing = 0, false
		}
		u.out.Commands[at].Open = u.wrapped(name, w, inner, start, 1, w.verb != "")
	}
}

func ReadTrap(words []string) (text string, onlyAtExit bool) {
	args := words[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) < 2 || strings.HasPrefix(args[0], "-") {
		return "", false
	}
	return args[0], !slices.ContainsFunc(args[1:], func(signal string) bool { return !slices.Contains(exitSignals, strings.ToUpper(signal)) })
}

func KeepsTraps(words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool {
		return shortFlag(word, 'E', "") || shortFlag(word, 'T', "") || slices.Contains(trapOptions, word)
	})
}

func ShellSettings(variable string) bool {
	return slices.Contains(shellSettings, variable)
}

func StaysInShell(words []string) bool {
	return words[0] == "shopt" && slices.Contains(words, lastStageOption)
}

func shellSettingWords(args []string) []string {
	var out []string
	for i, arg := range args[:max(len(args)-1, 0)] {
		if arg == "-O" || arg == "-o" {
			out = append(out, args[i+1])
		}
	}
	return out
}

func ExpandedText(text string) string {
	return `: "` + text + `"`
}

func (u *unwrapper) script(s Script) {
	if strings.TrimSpace(s.Text) != "" {
		u.out.Scripts = append(u.out.Scripts, s)
	}
}

func (u *unwrapper) wrapped(name string, w wrapper, call Call, start, i int, awaitsVerb bool) bool {
	words, asWritten := call.Words, false
	if !u.first(name, w, awaitsVerb, call, start, i) {
		return false
	}
	for i < len(words) {
		word := words[i]
		if word == loneDash && w.dash {
			call.clearsHome()
			i++
			continue
		}
		if len(word) < 2 || word[0] != '-' {
			if !awaitsVerb {
				break
			}
			if word != w.verb {
				return false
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
			return false
		}
		found, width := w.read(words, i)
		before, guesses := call, false
		for _, option := range found {
			switch option.kind {
			case optLookup:
				return false
			case optSplit:
				u.open = true
				if !u.pays(words) {
					return false
				}
				split := call.script(append([]string{name, option.value}, words[min(i+width, len(words)):]...)...)
				split.Written = shown(words)
				u.script(split)
				return false
			case optFolder, optMayFolder:
				call.Place = call.entersAsWritten(option.value)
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
			case optAssign:
				call.Values = call.Values.Over()
				call.assigns(option.value)
			case optClear:
				call.clearsHome()
			case optUnset:
				call.Values = call.Values.Over()
				call.Values.Remove(Written(option.value))
				call.Given = call.Given.With(Written(option.value))
			case optUnknown:
				guesses = true
			}
		}
		if guesses {
			if width == 1 {
				before = call
			}
			alone := u.wrapped(name, w, before, start, i+1, awaitsVerb)
			next := u.wrapped(name, w, call, start, i+2, awaitsVerb)
			return alone || next
		}
		i += width
	}
	if awaitsVerb {
		u.open = true
		return false
	}
	if w.account {
		call.clearsHome()
	}
	if w.dash && wordAt(words, i) == loneDash {
		call.clearsHome()
		i++
	}
	if w.assigns {
		call.Values = call.Values.Over()
		for ; i < len(words) && strings.IndexByte(words[i], '=') > 0; i++ {
			call.assigns(words[i])
		}
	}
	if w.operands > 0 && Unread(wordAt(words, i)) {
		u.mayBeOption(name, w, call, start, i)
	}
	if w.entersOperand && i < len(words) {
		call.Place = call.entersAsWritten(words[i])
	}
	i += w.operands
	if w.startsShell && i >= len(words) {
		call.Words = []string{defaultShell}
		u.command(call, start+i)
		return true
	}
	open := i >= len(words) && (w.verb == "" || w.operands > 0)
	u.open = u.open || i >= len(words)
	rest := call.from(i)
	switch {
	case w.trailing && strings.HasPrefix(wordAt(words, i), loneDash):
		u.open = true
		w.operands, w.trailing = 0, false
		u.wrapped(name, w, call, start, i, false)
		return false
	case w.joins && !asWritten && len(rest.Words) > 0 && needsShell(rest.Words):
		if u.pays(rest.Words) {
			u.script(call.script(rest.Words...))
		}
		return false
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
	return open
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

func (c *Call) clearsHome() {
	c.Values = c.Values.Over()
	c.Values.Remove(homeVariable)
}

func AssignedName(word string) (name string, assigns bool) {
	bare := inputQuotes.Replace(Written(word))
	name, _, assigns = strings.Cut(bare, "=")
	name, _, _ = strings.Cut(strings.TrimSuffix(name, "+"), "[")
	if Unread(word) && (!assigns || strings.ContainsAny(name, expansionChars)) {
		return UnreadWord(name), !strings.HasPrefix(bare, loneDash)
	}
	return name, assigns
}

func AssignedValue(word string) string {
	_, value, _ := strings.Cut(Written(word), "=")
	if Unread(word) {
		return UnreadWord(value)
	}
	return value
}

func (c *Call) assigns(word string) {
	name, _ := AssignedName(word)
	c.Values.Hold(name, c.origin([]string{word}))
	c.Values.Assign(name, AssignedValue(word))
	if value := AssignedValue(word); !Unread(name) && !Unread(value) {
		c.Given = c.Given.With(name, []string{value})
	} else {
		c.Given = c.Given.With(name)
	}
	c.LastStaysIn, c.KeepsTraps = c.LastStaysIn || ShellSettings(name), c.KeepsTraps || ShellSettings(name)
	c.Globs = c.Globs.With(GlobSettingsFrom(name))
}

type shellRun struct {
	texts   []string
	script  string
	at      int
	command bool
	input   bool
	idle    idleness

	keywords bool
}

func (r shellRun) readsInput() bool {
	return r.idle != onlyTells && !r.command && (r.input || !NamesFile(r.script))
}

func readShell(name string, args []string) shellRun {
	var r shellRun
	checked, plain := false, slices.Contains(checkingShells, name)
	for ; r.at < len(args); r.at++ {
		word := args[r.at]
		if word == "--" || word == "-" {
			r.at++
			break
		}
		if strings.HasPrefix(word, "--") {
			plain = false
			option, text, attached := strings.Cut(word, "=")
			switch {
			case r.at == 0 && slices.Contains(shellTells, word):
				return shellRun{idle: onlyTells}
			case slices.Contains(shellLongTexts, option) && attached:
				r.texts = append(r.texts, text)
			case slices.Contains(shellLongTexts, option):
				r.at++
				r.texts = append(r.texts, wordAt(args, r.at))
			case slices.Contains(shellLongValues, word):
				r.at++
			}
			continue
		}
		if len(word) < 2 || word[0] != '-' && word[0] != '+' {
			break
		}
		plain = plain && strings.Trim(word, checkLetters) == ""
		checked = checked || strings.Contains(word, "n")
		for _, letter := range word[1:] {
			switch letter {
			case 'c':
				r.command = true
			case 's':
				r.input = true
			case 'k':
				r.keywords = true
			case 'o', 'O':
				r.at++
				r.keywords = r.keywords || wordAt(args, r.at) == keywordOption
			case 'C':
				if name == "fish" {
					r.at++
					r.texts = append(r.texts, wordAt(args, r.at))
				}
			}
		}
	}
	if !r.command {
		r.script = wordAt(args, r.at)
	}
	if checked && plain {
		r.idle = onlyChecks
	}
	return r
}

func (u *unwrapper) shell(name string, call Call) {
	args := call.Words[1:]
	call.Shell = name
	call.KeepsTraps = call.KeepsTraps || KeepsTraps(args)
	call.LastStaysIn = call.LastStaysIn || slices.Contains(lastStageStays, name) || slices.Contains(args, lastStageOption)
	call.Globs = call.Globs.With(globSettingsNamed(shellSettingWords(args))).With(GlobSettings{Recursive: name == "zsh"})
	run := readShell(name, args)
	upstream := call.Upstream
	if call.Args.Kind == InputNone {
		upstream = nil
	}
	call.Context = call.passes(args[min(run.at+1, len(args)):], upstream)
	for _, text := range run.texts {
		u.script(call.script(text))
	}
	if !run.command {
		if run.readsInput() {
			u.script(call.script(call.Stdin.Text))
		}
		return
	}
	if run.at >= len(args) {
		u.out.Commands[len(u.out.Commands)-1].Open = true
		return
	}
	call.Context = call.Holding(PositionalValues, call.origin(args[run.at+1:]))
	if call.Args.Kind == InputNone && !call.Found {
		call.Context = call.binds(args[run.at+1:])
	}
	u.script(call.script(args[run.at]))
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
	var inFolder *Place
	for i := 1; i < len(words) && u.effort.Spend(1); i++ {
		if !slices.Contains(findRunsCommand, words[i]) {
			continue
		}
		inner := call
		inner.Found, inner.Settled = true, nil
		if slices.Contains(findRunsInFolder, words[i]) {
			if inFolder == nil && u.effort.Spend(len(words)) {
				starts := call.entersAsWritten(startFolders(words[1:])...)
				inFolder = &starts
			}
			if inFolder == nil {
				return
			}
			inner.Place = *inFolder
		}
		from := i + 1
		i = execEnd(words, from)
		inner.Words = words[from:i]
		u.command(inner, start+from)
	}
}

func (u *unwrapper) git(call Call, start int) bool {
	options, at := gitOwnOptions(call.Words[1:])
	for _, option := range options {
		if option.name == gitFolderFlag {
			call.Place = call.entersAsWritten(option.value)
		}
	}
	at++
	call.Shell = gitShell
	sub, rest := wordAt(call.Words, at), call.from(at+1).Words
	switch sub {
	case "":
		u.open = true
	case "config":
		u.open = u.open || opensGitConfig(rest)
	case "bisect":
		return u.bisect(call, rest, start+at+1)
	case "rebase":
		return u.rebase(call, readGit(sub, rest))
	case "submodule":
		return u.submodule(call, rest)
	}
	return false
}

func (u *unwrapper) bisect(call Call, rest []string, start int) bool {
	if len(rest) > 0 && rest[0] != "run" {
		return false
	}
	u.open = true
	if len(rest) < 2 {
		return len(rest) == 1
	}
	call.Words, call.Place = rest[1:], call.Enter()
	u.command(call, start+1)
	return false
}

func (u *unwrapper) rebase(call Call, given gitWords) bool {
	u.open = true
	call.Place = call.Enter()
	for _, option := range given.given("-x", "--exec") {
		if option.missing {
			return true
		}
		u.script(call.script(option.value))
	}
	return false
}

func (u *unwrapper) submodule(call Call, rest []string) bool {
	rest = afterForeachOptions(rest)
	if len(rest) > 0 && rest[0] != "foreach" {
		return false
	}
	u.open = true
	if len(rest) == 0 {
		return false
	}
	if rest = afterForeachOptions(rest[1:]); len(rest) == 0 {
		return true
	}
	call.Place = call.Enter()
	if !u.pays(rest) {
		return false
	}
	call.Context = call.Holding(PositionalValues, call.origin(rest[1:]))
	script := call.script(rest[0])
	if len(rest) > 1 {
		script.Text += " " + shown(rest[1:])
	}
	if call.Args.Kind != InputNone && len(call.Replaced) == 0 {
		script.Text += ` "$@"`
	}
	u.script(script)
	return false
}

func afterForeachOptions(words []string) []string {
	for len(words) > 0 && slices.Contains(foreachOptions, words[0]) {
		words = words[1:]
	}
	return words
}

func startFolders(args []string) []string {
	var out []string
	for _, start := range readFind(args).starts {
		out = append(out, start)
		if !Unread(start) {
			out = append(out, path.Dir(start))
		}
	}
	return out
}

func execCloses(words []string, start, i int) bool {
	return words[i] == ";" || (words[i] == "+" && i > start && words[i-1] == "{}")
}

func programName(word string) string {
	name := word[strings.LastIndexByte(word, '/')+1:]
	if found, ok := strings.CutPrefix(name, zshLookup); ok && name == word {
		name = found
	}
	if name != "" {
		return name
	}
	return word
}
