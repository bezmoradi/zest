package domain

import (
	"iter"
	"path/filepath"
	"slices"
	"strings"
)

const (
	detailSeparator     = "; "
	autopilotAsks       = "autopilot asks: "
	HoldUnreadable      = autopilotAsks + "can't read this command clearly"
	ExhaustedAsks       = "it's too long or too nested for Zest to check"
	HoldExhausted       = autopilotAsks + ExhaustedAsks
	HoldFolders         = autopilotAsks + "it changes folder too many times to follow"
	HoldUnreadCommand   = autopilotAsks + "it runs a command Zest can't read"
	HoldStdinScript     = autopilotAsks + "a shell runs a script from its input, which Zest can't see"
	HoldDeleteOutside   = autopilotAsks + "it deletes outside the project"
	HoldDeleteGit       = autopilotAsks + "it deletes the project's .git folder"
	HoldDeleteAfterCd   = autopilotAsks + "it deletes a relative path after changing folder"
	HoldDeleteUp        = autopilotAsks + "it deletes a path with .."
	HoldDeleteUnread    = autopilotAsks + "it deletes a path Zest can't read"
	HoldDeleteInput     = autopilotAsks + "it deletes paths it reads from its input"
	HoldDeleteLinks     = autopilotAsks + "it deletes through links, which can lead outside the project"
	HoldGitPush         = autopilotAsks + "git push" + alwaysAsks
	HoldGitReset        = autopilotAsks + "git reset --hard throws away uncommitted work"
	HoldGitClean        = autopilotAsks + "git clean deletes untracked files"
	HoldGitDiscard      = autopilotAsks + "it throws away uncommitted git changes"
	HoldGitStash        = autopilotAsks + "it deletes a git stash"
	HoldGitBranch       = autopilotAsks + "it deletes a git branch"
	HoldGitProgram      = autopilotAsks + "git runs a program this command names"
	HoldGitUnread       = autopilotAsks + "a git word Zest can't read"
	HoldWriteSettings   = autopilotAsks + "it writes to a settings file in your home folder"
	HoldWriteUnnamed    = HoldMayWriteHome + ", whose name Zest can't read"
	HoldMayWriteHome    = autopilotAsks + "it may write to a settings file in your home folder"
	HoldMayWriteGit     = autopilotAsks + "it may write a git hook or a repository's git config"
	HoldMayWriteOwn     = autopilotAsks + "it may write to Zest's own config or state folder"
	HoldEditSettings    = autopilotAsks + "an edit of a settings file in your home folder"
	HoldWriteGit        = autopilotAsks + "it writes a git hook or a repository's git config"
	HoldEditGit         = autopilotAsks + "an edit of a git hook or a repository's git config"
	HoldEditSecret      = autopilotAsks + "an edit of a secret-looking file"
	HoldEditReadOnly    = autopilotAsks + "an edit of " + readOnlyFile
	HoldWriteOwn        = autopilotAsks + "it writes to Zest's own config or state folder"
	HoldEditOwn         = autopilotAsks + "an edit in Zest's own config or state folder"
	HoldDownloadShell   = autopilotAsks + "it pipes a download into a shell"
	HoldDownloadProgram = autopilotAsks + "it runs a download as a program"
	HoldStdinProgram    = autopilotAsks + "an interpreter runs a program from its input, which Zest can't see"
	HoldPublish         = autopilotAsks + "it publishes"
	HoldDisk            = autopilotAsks + "it can wipe a disk"
	HoldReadSecret      = autopilotAsks + "a read of a secret-looking file"
	HoldSearchSecret    = autopilotAsks + "a search of a secret-looking file"
	askListFromSettings = " is on your ask list (permissions.ask)"
	alwaysAsks          = " always asks"
	readOnlyFile        = "a read-only file, which the edit replaces anyway"
	gitFolderFlag       = "-C"
	gitSettingFlag      = "-c"
	gitSettingFromEnv   = "--config-env"
	pathSteps           = 40
	pathBytesPerStep    = 8
	deleteSteps         = 100
	maxSubjectRunes     = 80
	subjectHeadRunes    = 24
	shredValues         = "ns"
)

var HoldNesting = autopilotAsks + "it has " + DenyNestingDetail

var builtinAsk = []Entry{PrefixEntry("sudo"), PrefixEntry("doas"), PrefixEntry("su"), PrefixEntry("git", "push"), PrefixEntry(zestProgram, "extension")}

var (
	tempFolders         = []string{"/tmp", "/private/tmp"}
	fileWriters         = []string{"tee", "cp", "mv", "install", "ln", "rsync", "truncate", "sed", "perl", "ruby", "curl", "wget", "tar", "bsdtar", "unzip", "sort", "touch", "patch"}
	downloaders         = []string{"curl", "wget"}
	publishers          = map[string][]string{"npm": {"publish"}, "pnpm": {"publish"}, "yarn": {"publish"}, "cargo": {"publish"}, "docker": {"push"}}
	quietDevices        = []string{"/dev/null", "/dev/stdout", "/dev/stderr"}
	GlobChars           = "*?["
	gitDiscards         = []string{"-f", "-p", "--force", "--ours", "--patch", "--pathspec-from-file", "--theirs"}
	gitPlaces           = []string{"--git-dir", "--work-tree", "--namespace"}
	gitCreates          = []string{"-b", "-B", "--orphan"}
	gitReadsWords       = []string{"push", "reset", "clean", "restore", "stash", "branch"}
	gitConfigValueFlags = []string{"--blob", "--type", "--default", "--comment", "--value", "--url", "-t"}
	gitConfigReads      = []string{"--get", "--get-all", "--get-regexp", "--get-urlmatch", "--get-color", "--get-colorbool", "-l", "--list", "--blob"}
	gitConfigWrites     = []string{"--add", "--replace-all", "--unset", "--unset-all", "--rename-section", "--remove-section", "-e", "--edit"}
	gitConfigVerbs      = map[string]bool{"get": false, "list": false, "set": true, "unset": true, "edit": true, "rename-section": true, "remove-section": true}
	gitSetupConfig      = []string{"-c", "--config", "--template"}
)

type Asklist struct {
	Entries []Entry
}

type Spot struct {
	Root     string
	RealRoot string
	Places   Places
	Effort   *Effort
	IsFolder func(path string) bool
	Exists   func(path string) bool
	ReadText func(path string) (text string, ok bool)
	Ignored  func(path string, effort *Effort) IgnoreFinding
	Expand   func(pattern string, settings GlobSettings, effort *Effort) (found []string, whole bool)

	WalkFolder FolderWalk

	countsRebuilt bool

	onDisk func(path string) (string, bool)
	made   *madePlaces

	unnamed map[placedWord]bool
	scripts map[string]Survey
	lists   map[string]string
}

type placedWord struct {
	word  string
	place string
}

func NewSpot(root string, places Places, seen Classification, stopped <-chan struct{}) Spot {
	return Spot{Root: root, RealRoot: seen.RealRoot, Places: places, onDisk: seen.RealPath, made: &madePlaces{folders: map[string]bool{}, gone: map[string]bool{}}, IsFolder: seen.IsFolder, Exists: seen.Exists, ReadText: seen.ReadText, Ignored: seen.Ignored, Expand: seen.Expand, WalkFolder: seen.WalkFolder, Effort: NewEffort(stopped), unnamed: map[placedWord]bool{}, lists: map[string]string{}}
}

func HoldOn(hold, subject string) string {
	subject = Written(subject)
	if line, _, more := strings.Cut(subject, "\n"); more {
		subject = line + "…"
	}
	if runes := []rune(subject); len(runes) > maxSubjectRunes {
		subject = string(runes[:subjectHeadRunes]) + "…" + string(runes[len(runes)-(maxSubjectRunes-subjectHeadRunes):])
	}
	return hold + ": " + subject
}

func AlsoReadOnly(hold string) string {
	return hold + detailSeparator + readOnlyFile
}

func shown(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = shellWord(w)
	}
	return strings.Join(out, " ")
}

func (c Call) shown(words []string) string {
	out := make([]string, len(words))
	for i, word := range words {
		written, pattern := c.Patterns[word]
		if !pattern {
			written = shellWord(word)
		}
		out[i] = written
	}
	return strings.Join(out, " ")
}

func shellWord(w string) string {
	if Unread(w) || PlainWord(w) {
		return Written(w)
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

func HoldBuiltin(calls [][]string) string {
	if e, ok := matchCalls(builtinAsk, calls); ok {
		return autopilotAsks + strings.Join(e.Words, " ") + alwaysAsks
	}
	return SelfGrantHold(calls)
}

func AlwaysAsksWhy(calls [][]string, ask Asklist) string {
	if e, ok := matchCalls(builtinAsk, calls); ok {
		return strings.Join(e.Words, " ") + alwaysAsks
	}
	for _, words := range calls {
		if why := selfGrantWhy(words); why != "" {
			return why
		}
	}
	if e, ok := matchCalls(ask.Entries, calls); ok {
		return e.String() + askListFromSettings
	}
	return ""
}

func (e Entry) coversAlwaysAsk(ask Asklist) bool {
	return e.alwaysAskCovered(ask) != ""
}

func (e Entry) alwaysAskCovered(ask Asklist) string {
	if e.Prefix && LeavesCommandOpen(e.Words) {
		return "any command"
	}
	folded := Entry{Words: withFoldedProgram(e.Words), Prefix: e.Prefix}
	at := slices.IndexFunc(slices.Concat(builtinAsk, selfGrantEntries, ask.Entries), func(a Entry) bool {
		return folded.Matches(withFoldedProgram(a.Words))
	})
	if at < 0 {
		return ""
	}
	return shown(slices.Concat(builtinAsk, selfGrantEntries, ask.Entries)[at].Words)
}

func (a Asklist) Hold(calls [][]string) string {
	if e, ok := matchCalls(a.Entries, calls); ok {
		return autopilotAsks + e.String() + askListFromSettings
	}
	return ""
}

func (s Spot) CallHold(step Step) string {
	s.scripts = step.surveys()
	for _, call := range step.Commands {
		if Unread(call.Words[0]) && !call.scriptOfUV() {
			return HoldOn(HoldUnreadCommand, call.Words[0])
		}
		name := ProgramKey(call.Words[0])
		hold := s.commandHold(name, call)
		if hold == "" {
			hold = s.listedHold(name, call)
		}
		if s.Effort.Spent() {
			return HoldExhausted
		}
		if hold != "" {
			return hold
		}
	}
	return ""
}

func (s Script) Hold() string {
	switch {
	case s.Unread:
		return HoldOn(HoldUnreadCommand, s.Written)
	case s.HoldsReplaced(s.Text) && s.Values.Of(ReplacedValues).Kind == InputDownload:
		return HoldOn(HoldDownloadShell, s.Text)
	}
	return ""
}

func (s Spot) commandHold(name string, call Call) string {
	if hold := programHold(name, call); hold != "" {
		return hold
	}
	words, args := call.Words, call.Words[1:]
	fed := call.Args.Kind != InputNone
	files, rewrites := rewritten(name, args)
	switch {
	case call.Read && slices.ContainsFunc(call.ownText(), Unread):
		return call.script(call.ownText()...).Hold()
	case fed && call.Open:
		return HoldOn(HoldUnreadCommand, call.shown(words))
	case deletesOnly(name, args):
		if fed {
			return HoldOn(HoldDeleteInput, call.shown(words))
		}
		if hold := s.deletes(operands(args), call, nil); hold != "" {
			return hold
		}
		return s.removedHold(operands(args), removesFolders(name, args), call)
	case name == "find":
		return s.findHold(call)
	case name == "git":
		return s.gitHold(args, call)
	case name == "gh":
		if hold := releaseHold(call); hold != "" {
			return hold
		}
		if hold := s.gitHubCloneHold(call); hold != "" {
			return hold
		}
		return cloudHold(name, call)
	case cloudTools[name].judge != nil:
		return cloudHold(name, call)
	case publishers[name] != nil:
		return publishHold(name, call)
	case strings.HasPrefix(name, "mkfs"):
		return HoldOn(HoldDisk, call.shown(words))
	case name == "dd":
		if hold := s.writesHold(slices.Values(ddTargets(args)), call); hold != "" {
			return hold
		}
		return ddHold(call)
	case slices.Contains(fileWriters, name):
		deleted, deletes := s.deletedBy(name, args, call)
		if fed && deletes {
			hold, judged := "", false
			if name == "mv" {
				hold, judged = s.movedListHold(args, call)
			}
			switch {
			case !judged:
				return HoldOn(HoldDeleteInput, call.shown(words))
			case hold != "":
				return hold
			}
			deleted = nil
		}
		if hold := s.deletes(deleted, call, nil); hold != "" {
			return hold
		}
		if name == "rsync" {
			if hold := s.syncedHold(args, call); hold != "" {
				return hold
			}
		}
		s = s.replacingLinks(name, args, call)
		hold := s.writesHold(writeTargets(name, args), call)
		if matched, ok := s.withMatches(name, args, call); hold != "" && ok {
			hold = s.writesHold(writeTargets(name, matched), call)
		}
		if hold != "" {
			return hold
		}
		return s.contentsHold(name, args, call)
	case rewrites:
		return s.writesHold(slices.Values(files), call)
	case slices.Contains(shells, name):
		run := readShell(name, args)
		if run.idle != runsProgram {
			return ""
		}
		if Unread(run.script) || openFile(run.script) || slices.Contains(foreignShells, name) && (run.command || len(run.texts) > 0) {
			return HoldOn(HoldUnreadCommand, call.shown(words))
		}
		if (call.Stdin.Kind != InputNone || fed) && run.readsInput() {
			if namesUnclearly(run.script) {
				return HoldOn(HoldUnreadCommand, call.shown(words))
			}
			return HoldOn(HoldStdinScript, call.shown(words))
		}
	}
	return ""
}

func (c Call) ownText() []string {
	if ProgramKey(c.Words[0]) == "trap" {
		text, _ := ReadTrap(c.Words)
		return []string{text}
	}
	return c.Words[1:]
}

func operands(args []string) []string {
	var out []string
	for i, a := range args {
		if a == "--" {
			return append(out, args[i+1:]...)
		}
		if len(a) > 1 && a[0] == '-' {
			continue
		}
		out = append(out, a)
	}
	return out
}

func deletesOnly(name string, args []string) bool {
	return slices.Contains(deleters, name) && (name != "shred" || shredRemoves(args))
}

func (s Spot) deletes(paths []string, call Call, sparesGit func(start string) bool) string {
	for _, p := range paths {
		if !s.Effort.Spend(deleteSteps) {
			return HoldExhausted
		}
		if hold := s.deleteHold(p, call, sparesGit); hold != "" {
			return hold
		}
	}
	return ""
}

func (s Spot) deleteHold(p string, call Call, sparesGit func(start string) bool) string {
	if Unread(p) {
		if temp, own := call.Temps[p]; own {
			if hold, known := s.tempHold(temp, call); known {
				return hold
			}
		}
		return HoldOn(HoldDeleteUnread, p)
	}
	if climbs(p) {
		return HoldOn(HoldDeleteUp, Tilde(p, s.Places.Home))
	}
	if !filepath.IsAbs(p) && call.AfterCd && (!call.Found || !strings.HasPrefix(p, foundPath)) {
		return HoldOn(HoldDeleteAfterCd, Tilde(p, s.Places.Home))
	}
	abs := s.absolute(p)
	if hold := s.placeHold(abs, p, call, sparesGit); hold != "" {
		return hold
	}
	targets, whole := s.matches(abs, call.Globs)
	if hold := s.matchesHold(targets[1:], abs, p, call, sparesGit); hold != "" {
		return hold
	}
	if !whole {
		return HoldExhausted
	}
	return ""
}

func (s Spot) matchesHold(targets []string, abs, written string, call Call, sparesGit func(start string) bool) string {
	judged := ""
	for _, target := range targets {
		folder := filepath.Dir(target)
		alike := !entersFolder(written) && !SameName(filepath.Base(target), ".git")
		if alike && folder == judged {
			if !s.Effort.Spend(1) {
				return HoldExhausted
			}
			continue
		}
		if !s.Effort.Spend(deleteSteps) {
			return HoldExhausted
		}
		if hold := s.placeHold(target, s.matchedName(written, abs, target), call, sparesGit); hold != "" {
			return hold
		}
		if alike {
			judged = folder
		}
	}
	return ""
}

func (s Spot) placeHold(abs, p string, call Call, sparesGit func(start string) bool) string {
	reached := s.deleted(abs, p)
	for _, path := range []string{abs, reached} {
		if root, inside := s.projectOf(path); inside && gitFolder(root, path, call.Globs, func() bool { return sparesGit != nil && sparesGit(p) }) {
			return HoldOn(HoldDeleteGit, Tilde(p, s.Places.Home))
		}
	}
	if _, inside := s.projectOf(reached); inside {
		return ""
	}
	if !slices.ContainsFunc(tempFolders, func(t string) bool { return within(reached, t) && !same(reached, t) }) {
		return HoldOn(HoldDeleteOutside, Tilde(p, s.Places.Home))
	}
	return ""
}

func climbs(p string) bool {
	return strings.Contains(p, "..") && slices.Contains(strings.Split(filepath.ToSlash(p), "/"), "..")
}

func (s Spot) absolute(written string) string {
	if filepath.IsAbs(written) {
		return filepath.Clean(written)
	}
	return filepath.Join(s.Root, written)
}

func entersFolder(written string) bool {
	return strings.HasSuffix(written, "/") || strings.HasSuffix(written, "/.")
}

func (s Spot) deleted(abs, written string) string {
	if s.onDisk == nil {
		return abs
	}
	if entersFolder(written) {
		if real, ok := s.RealPath(abs); ok {
			return real
		}
		return abs
	}
	parent, ok := s.RealPath(filepath.Dir(abs))
	if !ok {
		return abs
	}
	return filepath.Join(parent, filepath.Base(abs))
}

func ShownEditPath(path, root, home string) string {
	if root != "" && filepath.IsAbs(path) && within(path, root) {
		if rel, err := filepath.Rel(root, path); err == nil && rel != "." {
			return Tilde(filepath.ToSlash(rel), home)
		}
	}
	return Tilde(path, home)
}

func Tilde(path, home string) string {
	if strings.HasPrefix(path, "~") {
		return "./" + path
	}
	if home == "" || !filepath.IsAbs(path) || !within(path, home) {
		return path
	}
	rel, err := filepath.Rel(home, path)
	if err != nil {
		return path
	}
	if rel == "." {
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}

func (s Spot) projectOf(path string) (string, bool) {
	for _, root := range []string{s.Root, s.RealRoot} {
		if root != "" && within(path, root) {
			return root, true
		}
	}
	return "", false
}

func same(a, b string) bool {
	return within(a, b) && within(b, a)
}

func gitFolder(root, path string, globs GlobSettings, spared func() bool) bool {
	rel, err := filepath.Rel(FoldName(filepath.Clean(root)), FoldName(path))
	if err != nil {
		return true
	}
	if rel == "." {
		return !spared()
	}
	first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	if SameName(first, ".git") {
		return true
	}
	return strings.ContainsAny(first, GlobChars) && (strings.HasPrefix(first, ".") || globs.Hidden && globMatches(first, ".git"))
}

func (s Spot) gitHold(args []string, call Call) string {
	if !s.Effort.Spend(1 + len(args)) {
		return HoldExhausted
	}
	written := args
	addsWords := call.Args.Kind != InputNone && len(call.Replaced) == 0
	if addsWords {
		args = append(slices.Clone(args), AddedWord(foundPath), AddedWord(foundPath), AddedWord(foundPath))
	}
	unread := func(word string) string {
		if added(word) && addsWords {
			return HoldOn(HoldGitUnread, call.shown(call.Wrapper))
		}
		return HoldOn(HoldGitUnread, word)
	}
	options, at := gitOwnOptions(args)
	for _, o := range options {
		switch o.name {
		case gitFolderFlag:
			call.Place = call.Enter(o.value)
		case gitSettingFlag, gitSettingFromEnv:
			if hold := gitSettingHold(o); hold != "" {
				return hold
			}
		default:
			if Unread(o.words[0]) && !slices.Contains(gitPlaces, o.name) {
				return unread(o.words[0])
			}
		}
	}
	if at >= len(args) {
		return ""
	}
	sub, rest := args[at], args[at+1:]
	if Unread(sub) {
		return unread(sub)
	}
	subject := "git " + call.shown(written[min(at, len(written)):])
	if slices.Contains(gitReadsWords, sub) {
		if at := slices.IndexFunc(rest, func(a string) bool {
			return Unread(a) && (!added(a) || strings.HasPrefix(Written(a), "-"))
		}); at >= 0 {
			return unread(rest[at])
		}
	}
	given := readGit(sub, rest)
	if gitRunners[sub].runs(given) {
		return HoldOn(HoldGitProgram, subject)
	}
	if hold := s.writesHold(slices.Values(gitOutputs(sub, given)), call); hold != "" {
		return hold
	}
	if hold := s.checkedOutHold(sub, options, given, call); hold != "" {
		return hold
	}
	switch sub {
	case "config":
		return s.gitConfigHold(rest, subject, call, unread)
	case "init", "clone":
		if given.has(gitSetupConfig...) {
			return HoldOn(HoldWriteGit, subject)
		}
	case "push":
		return HoldOn(HoldGitPush, subject)
	case "reset":
		if given.has("--hard") {
			return HoldOn(HoldGitReset, subject)
		}
	case "clean":
		if !given.has("-n", "--dry-run") {
			return HoldOn(HoldGitClean, subject)
		}
	case "checkout":
		named := len(given.operands)
		if addsWords {
			named -= len(args) - len(written) - 1
		}
		if given.paths || given.has(gitDiscards...) || !given.has(gitCreates...) && (named > 1 || slices.ContainsFunc(given.operands, neverBranch)) {
			return HoldOn(HoldGitDiscard, subject)
		}
	case "switch":
		if given.has("-f", "--force", "--discard-changes") {
			return HoldOn(HoldGitDiscard, subject)
		}
	case "restore":
		if !given.has("-S", "--staged") || given.has("-W", "--worktree") {
			return HoldOn(HoldGitDiscard, subject)
		}
	case "stash":
		switch first := wordAt(rest, 0); {
		case added(first):
			return unread(first)
		case first == "drop" || first == "clear":
			return HoldOn(HoldGitStash, subject)
		}
	case "branch":
		if given.has("-D") || given.has("-d", "--delete") && given.has("-f", "--force") {
			return HoldOn(HoldGitBranch, subject)
		}
	}
	return ""
}

func neverBranch(operand string) bool {
	text := opening(operand)
	if text != "" && strings.IndexByte("./:", text[0]) >= 0 || strings.HasSuffix(strings.TrimRight(text, `"'`), "/") {
		return true
	}
	if !Unread(operand) {
		return strings.ContainsAny(text, GlobChars)
	}
	return slices.ContainsFunc(literalEnds(text), func(end string) bool { return strings.ContainsAny(end, GlobChars) || BraceExpands(end) })
}

func literalEnds(text string) []string {
	text = strings.TrimRight(text, `"'`)
	first := strings.IndexAny(text, "$`\"'\\")
	if first < 0 {
		return []string{text}
	}
	last := strings.LastIndexAny(text, "$`\"'\\()<>")
	end := text[last+1:]
	if text[last] == '$' && end != "" {
		end = end[1:]
	}
	if inside, after, closed := strings.Cut(end, "}"); closed && !strings.Contains(inside, "{") {
		end = after
	}
	return []string{text[:first], end}
}

func (s Spot) gitConfigHold(args []string, subject string, call Call, unread func(word string) string) string {
	var file, unclear string
	var global, reads, writes bool
	doubt := func(word string) {
		if unclear == "" {
			unclear = word
		}
	}
	var ops []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case shortened(a, "--global"):
			global = true
		case a == "-f" || shortened(a, "--file"):
			_, value, attached := cutValue(a, opening(a))
			if !attached {
				i++
				value = wordAt(args, i)
			}
			if Unread(value) && !oneWord(value) {
				doubt(value)
			}
			file = value
		case slices.Contains(gitConfigReads, a):
			reads = true
			if a == "--blob" {
				i++
			}
		case slices.ContainsFunc(gitConfigWrites, func(long string) bool { return a == long || shortened(a, long) }):
			writes = true
		case slices.Contains(gitConfigValueFlags, a):
			i++
		case strings.HasPrefix(a, "-"):
		case added(a) && strings.HasPrefix(Written(a), "-"), Unread(a) && !added(a) && !settingName(a):
			doubt(a)
			ops = append(ops, a)
		default:
			ops = append(ops, a)
		}
	}
	settled := reads || wordAt(args, 0) == wordAt(ops, 0)
	if len(ops) > 0 {
		if verbWrites, ok := gitConfigVerbs[ops[0]]; ok {
			writes, reads = verbWrites, !verbWrites
		}
	}
	switch {
	case reads && !writes && settled:
		return ""
	case unclear != "":
		return unread(unclear)
	case !writes && len(ops) < 2:
		return ""
	}
	switch {
	case file == "-":
		return ""
	case Unread(file):
		return HoldOn(HoldGitUnread, subject)
	case file != "":
		return s.WriteHold(Write{Path: file, Place: call.Place, Globs: call.Globs})
	case global:
		return HoldOn(HoldWriteSettings, subject)
	}
	return HoldOn(HoldWriteGit, subject)
}

func settingName(word string) bool {
	text := opening(word)
	return oneWord(word) && text != "" && (text[0] >= 'a' && text[0] <= 'z' || text[0] >= 'A' && text[0] <= 'Z')
}

func shortFlag(arg string, flag byte, takeValue string) bool {
	arg = opening(arg)
	if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
		return false
	}
	for i := 1; i < len(arg); i++ {
		if arg[i] == flag {
			return true
		}
		if strings.IndexByte(takeValue, arg[i]) >= 0 || strings.IndexByte(expansionChars, arg[i]) >= 0 {
			break
		}
	}
	return false
}

func (c Call) feeds(ops []string) bool {
	return c.Args.Kind != InputNone && (len(ops) == 0 || added(ops[0]))
}

func releaseHold(call Call) string {
	ops := operands(call.Words[1:])
	at := slices.Index(ops, "release") + 1
	switch {
	case call.feeds(ops), at > 0 && call.feeds(ops[at:]):
		return HoldOn(HoldUnreadCommand, call.shown(call.Words))
	case at > 0 && slices.Contains(ops[at:], "create"):
		return HoldOn(HoldPublish, call.shown(call.Words))
	}
	return ""
}

func publishHold(name string, call Call) string {
	words := call.Words
	ops := operands(words[1:])
	if call.feeds(ops) || len(ops) > 0 && Unread(ops[0]) {
		return HoldOn(HoldUnreadCommand, call.shown(words))
	}
	if slices.ContainsFunc(ops, func(a string) bool { return slices.Contains(publishers[name], a) }) {
		return HoldOn(HoldPublish, call.shown(words))
	}
	return ""
}

func ddHold(call Call) string {
	for _, a := range call.Words[1:] {
		value, ok := strings.CutPrefix(opening(a), "of=")
		if !ok {
			continue
		}
		if Unread(a) || strings.HasPrefix(value, "/dev/") && !slices.Contains(quietDevices, value) {
			return HoldOn(HoldDisk, call.shown(call.Words))
		}
	}
	return ""
}

func (s Spot) writesHold(paths iter.Seq[string], call Call) string {
	for path := range paths {
		if hold := s.WriteHold(Write{Path: path, Place: call.Place, Globs: call.Globs, Implied: path == currentFolder && !slices.Contains(call.Words, currentFolder)}); hold != "" {
			return hold
		}
	}
	return ""
}

func shredRemoves(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return shortened(a, "--remove") || shortFlag(a, 'u', shredValues)
	})
}

func ddTargets(args []string) []string {
	var out []string
	for _, a := range args {
		value, ok := strings.CutPrefix(opening(a), "of=")
		switch {
		case ok && Unread(a):
			out = append(out, UnreadWord(value))
		case ok:
			out = append(out, value)
		}
	}
	return out
}

func (s Spot) WriteHold(w Write) string {
	settings := HoldWriteSettings
	if w.Guessed && !filepath.IsAbs(w.Path) {
		settings = HoldMayWriteHome
	}
	if Unread(w.Path) {
		path, ok := InHome(w.Path, s.Places.Home)
		if !ok {
			return s.unreadWriteHold(w)
		}
		w.Path, settings = path, HoldMayWriteHome
	}
	if !s.Effort.Spend(w.steps(w.Path)) {
		return HoldExhausted
	}
	candidates := s.writtenAt(w, w.Path)
	for _, path := range candidates {
		found, whole := s.matches(path, w.Globs)
		if !whole || !s.Effort.Spend(len(found)*matchSteps) {
			return HoldExhausted
		}
		candidates = append(candidates, s.withReal(found[1:])...)
	}
	if slices.ContainsFunc(candidates, GitRunsFile) {
		return HoldOn(HoldWriteGit, Tilde(w.Path, s.Places.Home))
	}
	homes := s.spellings(s.Places.Home)
	at := slices.IndexFunc(candidates, func(path string) bool {
		return slices.ContainsFunc(homes, func(home string) bool { return HomeSettings(path, home) })
	})
	switch {
	case at >= 0 && w.Implied:
		return HoldOn(settings, Tilde(candidates[at], s.Places.Home))
	case at >= 0:
		return HoldOn(settings, Tilde(w.Path, s.Places.Home))
	}
	if slices.ContainsFunc(candidates, s.ownPlaces().OwnFolder) {
		return HoldOn(HoldWriteOwn, Tilde(w.Path, s.Places.Home))
	}
	if w.Lost && !filepath.IsAbs(w.Path) {
		return HoldOn(HoldFolders, Tilde(w.Path, s.Places.Home))
	}
	return ""
}

func (s Spot) writtenAt(w Write, path string) []string {
	return s.withReal(w.paths(s.Root, path))
}

func (s Spot) withReal(paths []string) []string {
	if s.onDisk == nil {
		return paths
	}
	for _, path := range paths {
		if real, ok := s.RealPath(path); ok && real != path {
			paths = append(paths, real)
		}
	}
	for _, path := range paths {
		if target, linked := s.hardLinked(path); linked {
			paths = append(paths, target)
		}
	}
	return paths
}

func (s Spot) ownPlaces() Places {
	var own Places
	for _, dir := range s.Places.Own {
		own.Own = append(own.Own, s.spellings(dir)...)
	}
	return own
}

func (s Spot) unreadWriteHold(w Write) string {
	if hold := s.changedListHold([]string{w.Path}, w.Listed, Call{Place: w.Place, Globs: w.Globs}); hold != "" {
		return hold
	}
	start := readableStart(w.Path, s.Places.Home)
	if start == "" && (!w.AfterCd || runsProcess(w.Path)) {
		return ""
	}
	if !s.Effort.Spend(w.steps(w.Path)) {
		return HoldExhausted
	}
	folder, name := filepath.Split(start)
	homes := s.spellings(s.Places.Home)
	own := s.ownPlaces()
	places := w.paths(s.Root, folder)
	if start == "" {
		places = places[1:]
	}
	for _, path := range s.withReal(places) {
		switch {
		case GitRunsFile(path):
			return HoldOn(HoldMayWriteGit, w.Path)
		case slices.ContainsFunc(homes, func(home string) bool {
			return HomeSettings(path, home) || same(path, home) && strings.HasPrefix(name, ".")
		}):
			return HoldOn(HoldWriteUnnamed, w.Path)
		case own.OwnFolder(path):
			return HoldOn(HoldMayWriteOwn, w.Path)
		}
	}
	return ""
}

func (s Spot) spellings(path string) []string {
	out := []string{path}
	if path == "" || s.onDisk == nil {
		return out
	}
	if real, ok := s.RealPath(path); ok && real != path {
		out = append(out, real)
	}
	return out
}

func GitRunsFile(path string) bool {
	if path == "" {
		return false
	}
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for i, part := range parts {
		if !SameName(part, ".git") {
			continue
		}
		rest := parts[i+1:]
		switch {
		case len(rest) == 0, SameName(rest[0], "hooks"):
			return true
		case len(rest) == 1 && (SameName(rest[0], "config") || SameName(rest[0], "config.worktree")):
			return true
		}
	}
	return false
}

func HomeSettings(path, home string) bool {
	if path == "" || home == "" || !within(path, home) {
		return false
	}
	rel, err := filepath.Rel(FoldName(filepath.Clean(home)), FoldName(filepath.Clean(path)))
	return err == nil && rel != "." && strings.HasPrefix(rel, ".")
}

func PipeHold(steps []Step) string {
	for _, step := range steps {
		for _, command := range step.Commands {
			from := command.Stdin.Or(command.Args)
			if from.Kind != InputDownload || from.By == "" {
				continue
			}
			name := ProgramKey(command.Words[0])
			if command.runByUV() {
				name = "uv"
			}
			if slices.Contains(shells, name) {
				if run := readShell(name, command.Words[1:]); run.idle == runsProgram && (run.command && command.Args.Kind == InputDownload || run.readsInput() && !namesUnclearly(run.script)) {
					return HoldOn(HoldDownloadShell, from.By+" | "+name)
				}
			}
			if p, ok := command.program(); ok && p.fromInput && !namesUnclearly(p.script) {
				return HoldOn(HoldDownloadProgram, from.By+" | "+name)
			}
		}
	}
	return ""
}

func AutopilotHold(detail string) (string, bool) {
	parts := strings.Split(detail, detailSeparator)
	for i, part := range parts {
		if !strings.HasPrefix(part, autopilotAsks) {
			continue
		}
		if i+1 < len(parts) && parts[i+1] == readOnlyFile {
			return AlsoReadOnly(part), true
		}
		return part, true
	}
	return "", false
}

func within(path, folder string) bool {
	rel, err := filepath.Rel(FoldName(filepath.Clean(folder)), FoldName(filepath.Clean(path)))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func BuiltinAsk() []Entry {
	return slices.Clone(builtinAsk)
}

func AutopilotAlwaysAsks() []string {
	out := autopilotHolds()
	for i, text := range out {
		out[i] = strings.TrimPrefix(strings.TrimPrefix(text, autopilotAsks), asks)
	}
	return out
}

func autopilotHolds() []string {
	fixed := []string{
		HoldDeleteOutside, HoldDeleteGit, HoldDeleteAfterCd, HoldDeleteUp, HoldDeleteUnread, HoldDeleteInput, HoldDeleteLinks, HoldDeleteIgnored, HoldMoveIgnored, HoldDeleteRepository, HoldDeleteUnchecked, HoldIgnoreUnread,
		HoldGitReset, HoldGitClean, HoldGitDiscard, HoldGitStash, HoldGitBranch, HoldGitProgram, HoldGitUnread,
		HoldWriteSettings, HoldWriteUnnamed, HoldMayWriteHome, HoldEditSettings, HoldWriteGit, HoldMayWriteGit, HoldChangeGit, HoldChangeGitUnchecked, HoldEditGit, HoldEditSecret, HoldWriteOwn, HoldMayWriteOwn, HoldEditOwn, HoldEditReadOnly, HoldDownloadShell, HoldDownloadProgram, HoldPublish, HoldTerraform, HoldCluster, HoldGitHub, HoldCloudDelete, HoldAddOn, HoldDisk,
		HoldUnreadCommand, HoldStdinScript, HoldStdinProgram, HoldReadSecret, HoldSearchSecret, HoldUnreadable, HoldNesting, HoldExhausted, HoldFolders, AsksReviewer, AsksRepeat,
	}
	own := selfGrantHolds()
	out := make([]string, 0, len(builtinAsk)+len(own)+len(fixed))
	for _, e := range builtinAsk {
		out = append(out, autopilotAsks+strings.Join(e.Words, " ")+alwaysAsks)
	}
	return append(append(out, own...), fixed...)
}
