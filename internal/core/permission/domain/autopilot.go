package domain

import (
	"cmp"
	"iter"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	ExhaustedAsks       = "it's too long or too nested for Zest to check"
	askListFromSettings = " is on your ask list (permissions.ask)"
	needsYes            = " needs your yes"
	gitFolderFlag       = "-C"
	gitSettingFlag      = "-c"
	gitSettingFromEnv   = "--config-env"
	pathSteps           = 40
	pathBytesPerStep    = 8
	deleteSteps         = 100
	shredValues         = "ns"
)

var (
	HoldUnreadable      = asks.Unreadable.Reason("can't read this command clearly")
	HoldDeleteOwn       = asks.ZestRules.Reason("it deletes Zest's own config or state folder, or something in it")
	HoldMayDeleteOwn    = asks.ZestRules.Reason("it may delete Zest's own config or state folder, or something in it")
	HoldFolders         = asks.Unreadable.Reason("it changes folder too many times to follow")
	HoldUnreadCommand   = asks.Unreadable.Reason("it runs a command Zest can't read")
	HoldStdinScript     = asks.Unreadable.Reason("a shell runs a script from its input, which Zest can't see")
	HoldDeleteOutside   = asks.DeleteOutside.Reason("it deletes outside the project")
	HoldDeleteGit       = asks.NoUndo.Reason("it deletes the project's .git folder")
	HoldDeleteAfterCd   = asks.DeleteOutside.Reason("it deletes a relative path after changing folder")
	HoldDeleteUp        = asks.DeleteOutside.Reason("it deletes a path with ..")
	HoldDeleteUnread    = asks.DeleteOutside.Reason("it deletes a path Zest can't read")
	HoldDeleteInput     = asks.DeleteOutside.Reason("it deletes paths it reads from its input")
	HoldDeleteLinks     = asks.DeleteOutside.Reason("it deletes through links, which can lead outside the project")
	HoldDeleteMadeLink  = asks.DeleteOutside.Reason("it deletes through a link the same command may make")
	HoldGitPush         = asks.Publish.Reason("git push" + needsYes)
	HoldGitReset        = asks.GitDiscard.Reason("git reset --hard throws away uncommitted work")
	HoldGitClean        = asks.GitDiscard.Reason("git clean deletes untracked files")
	HoldGitDiscard      = asks.GitDiscard.Reason("it throws away uncommitted git changes")
	HoldGitStash        = asks.GitDiscard.Reason("it deletes a git stash")
	HoldGitBranch       = asks.GitDiscard.Reason("it deletes a git branch")
	HoldGitProgram      = asks.GitHooks.Reason("git runs a program this command names")
	HoldGitUnread       = asks.Unreadable.Reason("a git word Zest can't read")
	HoldWriteSettings   = asks.HomeSettings.Reason("it writes to a settings file in your home folder")
	HoldWriteUnnamed    = asks.HomeSettings.Reason(HoldMayWriteHome.Text() + ", whose name Zest can't read")
	HoldMayWriteHome    = asks.HomeSettings.Reason("it may write to a settings file in your home folder")
	HoldWriteTooLong    = asks.Unreadable.Reason("it writes to a path that only a variable names, in a command too long for Zest to follow")
	HoldMayWriteGit     = asks.GitHooks.Reason("it may write a git hook or a repository's git config")
	HoldMayWriteOwn     = asks.ZestRules.Reason("it may write to Zest's own config or state folder")
	HoldEditSettings    = asks.HomeSettings.Reason("an edit of a settings file in your home folder")
	HoldWriteGit        = asks.GitHooks.Reason("it writes a git hook or a repository's git config")
	HoldEditGit         = asks.GitHooks.Reason("an edit of a git hook or a repository's git config")
	HoldEditSecret      = asks.ProtectedFiles.Reason("an edit of a secret-looking file")
	HoldEditReadOnly    = asks.ProtectedFiles.Reason("an edit of " + readOnlyFile)
	HoldWriteOwn        = asks.ZestRules.Reason("it writes to Zest's own config or state folder")
	HoldEditOwn         = asks.ZestRules.Reason("an edit in Zest's own config or state folder")
	HoldDownloadShell   = asks.Downloads.Reason("it pipes a download into a shell")
	HoldDownloadProgram = asks.Downloads.Reason("it runs a download as a program")
	HoldStdinProgram    = asks.Unreadable.Reason("an interpreter runs a program from its input, which Zest can't see")
	HoldPublish         = asks.Publish.Reason("it publishes")
	HoldDisk            = asks.Disk.Reason("it can wipe a disk")
	HoldReadSecret      = asks.ProtectedFiles.Reason("a read of a secret-looking file")
	HoldSearchSecret    = asks.ProtectedFiles.Reason("a search of a secret-looking file")
)

type askedEntry struct {
	entry  Entry
	reason asks.Reason
}

var (
	builtinAsk = slices.Concat(
		alwaysAsked(asks.OtherUser, PrefixEntry("sudo"), PrefixEntry("doas"), PrefixEntry("su"), PrefixEntry("pkexec"), PrefixEntry("run0"), PrefixEntry("sudoedit")),
		alwaysAsked(asks.Publish, PrefixEntry("git", "push"), PrefixEntry("git", "send-pack"), PrefixEntry("git", "subtree", "push"), PrefixEntry("git", "lfs", "push")),
	)
	builtinEntries = entriesOf(builtinAsk)
)

var (
	tempFolders         = []string{"/tmp", "/private/tmp"}
	downloaders         = []string{"curl", "wget"}
	publishers          = map[string][]string{"npm": {"publish"}, "pnpm": {"publish"}, "yarn": {"publish"}, "cargo": {"publish"}, "docker": {"push"}}
	quietDevices        = []string{"/dev/null", "/dev/stdout", "/dev/stderr"}
	GlobChars           = "*?["
	gitDiscards         = []string{"-f", "-p", "--force", "--ours", "--patch", "--pathspec-from-file", "--theirs"}
	gitPlaces           = []string{"--git-dir", "--work-tree", "--namespace"}
	gitCreates          = []string{"-b", "-B", "--orphan"}
	gitReadsWords       = []string{"push", "reset", "clean", "restore", "stash", "branch"}
	gitConfigValueFlags = []string{"--blob", "--type", "--default", "--comment", "--value", "--url", "-t"}
	gitConfigReads      = []string{"--get", "--get-all", "--get-regexp", "--get-urlmatch", "--get-color", "--get-colorbool", "-l", "--list"}
	gitConfigWrites     = []string{"--add", "--replace-all", "--unset", "--unset-all", "--rename-section", "--remove-section", "-e", "--edit"}
	gitConfigVerbs      = map[string]bool{"get": false, "list": false, "set": true, "unset": true, "edit": true, "rename-section": true, "remove-section": true}
	gitSetupConfig      = []string{"-c", "--config", "--template"}
)

type Asklist struct {
	Entries []Entry
}

type Spot struct {
	Root         string
	RealRoot     string
	Places       Places
	Effort       *Effort
	Kinds        asks.Set
	IsFolder     func(path string) bool
	Exists       func(path string) bool
	HoldsNothing func(path string) bool
	ReadText     func(path string) (text string, ok bool)
	Ignored      func(path string, effort *Effort) IgnoreFinding
	Expand       func(pattern string, settings GlobSettings, effort *Effort) (found []string, whole bool)

	WalkFolder FolderWalk

	Whole Survey

	countsRebuilt bool
	filledIn      bool
	named         bool
	namedOwn      bool
	renamed       bool
	reading       bool
	kept          []string
	words         map[asks.Reason]asks.Reason

	onDisk func(path string) (string, bool)
	made   *madePlaces

	unnamed map[placedWord]bool
	scripts map[string]Survey
	lists   map[string]Hold
}

type placedWord struct {
	word  string
	place string
}

func NewSpot(kinds asks.Set, root string, places Places, seen Survey, effort *Effort) Spot {
	known := places.looking(effort, seen.HoldsNothing)
	onDisk, realRoot := known.onDisk(seen.RealPath), seen.RealRoot
	if onDisk != nil && realRoot != "" {
		if real, ok := onDisk(realRoot); ok {
			realRoot = real
		}
	}
	return Spot{Kinds: kinds, Whole: seen, Root: root, RealRoot: realRoot, Places: known, onDisk: onDisk, made: &madePlaces{}, IsFolder: seen.IsFolder, Exists: seen.Exists, HoldsNothing: seen.HoldsNothing, ReadText: seen.ReadText, Ignored: seen.Ignored, Expand: seen.Expand, WalkFolder: seen.WalkFolder, Effort: effort, unnamed: map[placedWord]bool{}, lists: map[string]Hold{}}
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
		switch {
		case i == 0 && c.Typed != "":
			written = c.Typed
		case !pattern:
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

func (s Spot) BuiltinHold(calls [][]string) Hold {
	if hold := s.alwaysAskHold(calls); hold.Asks() {
		return hold
	}
	return s.selfGrantHold(calls)
}

func alwaysAsked(kind asks.Kind, entries ...Entry) []askedEntry {
	out := make([]askedEntry, len(entries))
	for i, e := range entries {
		out[i] = askedEntry{entry: e, reason: kind.Reason(strings.Join(e.Words, " ") + needsYes)}
	}
	return out
}

func entriesOf(asked []askedEntry) []Entry {
	out := make([]Entry, len(asked))
	for i, a := range asked {
		out[i] = a.entry
	}
	return out
}

func (s Spot) alwaysAskHold(calls [][]string) Hold {
	asked := slices.DeleteFunc(slices.Clone(builtinAsk), func(a askedEntry) bool { return !s.Kinds.Has(a.reason.Kind()) })
	if at, ok := matchCalls(entriesOf(asked), calls); ok {
		return HoldFor(asked[at].reason)
	}
	return Hold{}
}

func AlwaysAsksWhy(calls [][]string, ask Asklist) string {
	if at, ok := matchCalls(builtinEntries, calls); ok {
		return builtinAsk[at].reason.Text()
	}
	for _, words := range calls {
		if why, held := selfGrant(words); held {
			return why.Text()
		}
	}
	return ask.why(calls)
}

func (e Entry) coversAlwaysAsk(ask Asklist) bool {
	return e.alwaysAskCovered(ask) != ""
}

func (e Entry) alwaysAskCovered(ask Asklist) string {
	return e.covered(slices.Concat(builtinEntries, selfGrantEntries, ask.Entries))
}

func (e Entry) covered(asking []Entry) string {
	if e.Prefix && LeavesCommandOpen(e.Words) {
		return "any command"
	}
	for _, words := range commandsIn(e.Words) {
		folded := Entry{Words: withFoldedProgram(words), Prefix: e.Prefix}
		if e.Prefix {
			folded.Words = beforeVerb(folded.Words)
		}
		if at := slices.IndexFunc(asking, func(a Entry) bool { return folded.Matches(withFoldedProgram(a.Words)) }); at >= 0 {
			return shown(asking[at].Words)
		}
	}
	return ""
}

func (a Asklist) why(calls [][]string) string {
	if at, ok := matchCalls(a.Entries, calls); ok {
		return a.Entries[at].Typed() + askListFromSettings
	}
	return ""
}

func (a Asklist) Hold(calls [][]string) Hold {
	return Hold{kindless: a.why(calls)}
}

func (s Spot) CallHold(step Step) Hold {
	s.scripts = step.surveys()
	for _, call := range step.Commands {
		if hold := s.callHold(call); hold.Asks() {
			return hold
		}
		if s.Effort.Spent() {
			break
		}
	}
	return s.ExhaustedHold()
}

func (s Spot) ExhaustedHold() Hold {
	if !s.Effort.Spent() {
		return Hold{}
	}
	return s.TooLongHold()
}

func (s Spot) TooLongHold() Hold {
	if len(s.Kinds) == 0 {
		return Hold{}
	}
	return Hold{kindless: ExhaustedAsks}
}

func (s Spot) callHold(call Call) Hold {
	if Unread(call.Words[0]) && !call.scriptOfUV() {
		if hold := s.hold(HoldUnreadCommand, call.Words[0]); hold.Asks() {
			return hold
		}
		return s.afterUnreadHold(call)
	}
	name := ProgramKey(call.Words[0])
	if hold := s.reachedZestHold(call); hold.Asks() {
		return hold
	}
	readings := s.typedOut(name, call)
	for _, typed := range readings {
		if hold := s.commandHold(name, typed); hold.Asks() {
			return hold
		}
	}
	if hold := s.unseenHold(name, readings[len(readings)-1]); hold.Asks() {
		return hold
	}
	return s.listedHold(name, call)
}

func (s Spot) afterUnreadHold(call Call) Hold {
	call.Words = call.Words[1:]
	if len(call.Words) == 0 || Unread(call.Words[0]) || strings.HasPrefix(call.Words[0], "-") {
		return Hold{}
	}
	reached := Reach(s.Effort, call)
	if hold := s.BuiltinHold(reached.Words()); hold.Asks() {
		return hold
	}
	for _, inner := range reached.Commands {
		if hold := s.callHold(inner); hold.Asks() {
			return hold
		}
	}
	return Hold{}
}

func (s Spot) ScriptHold(script Script) Hold {
	if script.Unread {
		if hold := s.hold(HoldUnreadCommand, script.Written); hold.Asks() {
			return hold
		}
	}
	if script.HoldsReplaced(script.Text) && script.Values.Of(ReplacedValues).Kind == InputDownload {
		return s.hold(HoldDownloadShell, script.Text)
	}
	return Hold{}
}

func (s Spot) commandHold(name string, call Call) Hold {
	if hold := s.programHold(name, call); hold.Asks() {
		return hold
	}
	words, args := call.Words, call.Words[1:]
	fed := call.Args.Kind != InputNone
	files, rewrites := rewritten(name, args)
	_, packs := compressors[name]
	if call.Read && slices.ContainsFunc(call.ownText(), Unread) {
		if hold := s.ScriptHold(call.script(call.ownText()...)); hold.Asks() {
			return hold
		}
	}
	if fed && call.Open {
		if hold := s.hold(HoldUnreadCommand, call.shown(words)); hold.Asks() {
			return hold
		}
	}
	switch {
	case deletesOnly(name, args):
		if fed {
			if hold := s.fedDeleteHold(call); hold.Asks() {
				return hold
			}
		}
		paths := s.fromStart(operands(args), call)
		if hold := s.deletes(paths, call, nil); hold.Asks() {
			return hold
		}
		return s.removedHold(paths, removesFolders(name, args), call)
	case name == "hash" && hasFlag(args, 'p', ""):
		return s.hold(HoldUnreadCommand, call.shown(words))
	case name == "find":
		return s.findHold(readFind(args), call)
	case slices.Contains(fdPrograms, name):
		return s.fdHold(call)
	case name == "git":
		return s.gitHold(args, call)
	case name == "gh":
		if hold := s.releaseHold(call); hold.Asks() {
			return hold
		}
		if hold := s.gitHubCloneHold(call); hold.Asks() {
			return hold
		}
		return s.cloudHold(name, call)
	case cloudTools[name].judge != nil:
		return s.cloudHold(name, call)
	case publishers[name] != nil:
		return s.publishHold(name, call)
	case formatsDisk(name):
		return s.hold(HoldDisk, call.shown(words))
	case name == "dd":
		if hold := s.writesHold(slices.Values(ddTargets(args)), call); hold.Asks() {
			return hold
		}
		return s.ddHold(call)
	case writesFiles(name):
		lost := s.deletedBy(name, args, call)
		worded := func(hold Hold) Hold { return hold }
		if name == "mv" {
			worded = asMove
		}
		if fed && lost.any || lost.listed {
			hold, judged := Hold{}, false
			if name == "mv" {
				hold, judged = s.movedListHold(args, call)
			}
			if judged {
				lost.files = nil
			} else {
				hold = worded(s.fedDeleteHold(call))
			}
			if hold.Asks() {
				return hold
			}
		}
		if hold := s.deletes(lost.files, call, nil); hold.Asks() {
			return worded(hold)
		}
		if _, archives := archivedAway(name, args); archives {
			if hold := s.removedHold(lost.files, true, call); hold.Asks() {
				return hold
			}
		}
		if name == "rsync" {
			if hold := s.syncedHold(args, call); hold.Asks() {
				return hold
			}
		}
		s = s.replacingLinks(name, args, call)
		hold := s.writesHold(writeTargets(name, args), call)
		if matched, ok := s.withMatches(name, args, call); hold.Asks() && ok {
			hold = s.writesHold(writeTargets(name, matched), call)
		}
		if hold.Asks() {
			return hold
		}
		return s.contentsHold(name, args, call)
	case packs:
		return s.packedAwayHold(name, args, call)
	case rewrites:
		return s.writesHold(slices.Values(files), call)
	case slices.Contains(shells, name):
		run := readShell(name, args)
		if run.idle != runsProgram {
			return Hold{}
		}
		if run.keywords {
			return s.hold(HoldUnreadCommand, call.shown(words))
		}
		if Unread(run.script) || openFile(run.script) || slices.Contains(foreignShells, name) && (run.command || len(run.texts) > 0) {
			return s.hold(HoldUnreadCommand, call.shown(words))
		}
		if (call.Stdin.Kind != InputNone || fed) && run.readsInput() {
			if namesUnclearly(run.script) {
				return s.hold(HoldUnreadCommand, call.shown(words))
			}
			return s.hold(HoldStdinScript, call.shown(words))
		}
	}
	return Hold{}
}

func (s Spot) fedDeleteHold(call Call) Hold {
	if hold := s.hold(HoldDeleteInput, call.shown(call.Words)); hold.Asks() {
		return hold
	}
	list, known := s.listedFiles(call.Upstream)
	if !known {
		return Hold{}
	}
	for _, start := range list.find.starts {
		if slices.ContainsFunc(s.withReal(s.startFolders(start, call)), s.ownPlaces().touchOwn) {
			return s.hold(HoldMayDeleteOwn, Tilde(start, s.Places.Home))
		}
	}
	return Hold{}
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

func (s Spot) deletes(paths []string, call Call, sparesGit func(start string) bool) Hold {
	for _, p := range paths {
		if !s.Effort.Spend(deleteSteps) {
			return s.ExhaustedHold()
		}
		if hold := s.deleteHold(p, call, sparesGit); hold.Asks() {
			return hold
		}
	}
	return Hold{}
}

func (s Spot) deleteHold(p string, call Call, sparesGit func(start string) bool) Hold {
	if inOwnTemp(p) && !climbs(p) {
		if places, whole := s.reaches(p, false); whole && len(places) == 1 {
			return Hold{}
		}
	}
	if Unread(p) {
		if temp, own := call.Temps[p]; own {
			if hold, known := s.tempHold(temp, call); known {
				return hold
			}
		}
		path, temporary := call.Temporary[p]
		if !temporary {
			return s.unreadDeleteHold(p, call)
		}
		if !s.inUserTemp(s.deleted(s.absolute(path), path)) {
			return cmp.Or(s.deleteHold(path, call, sparesGit), s.hold(HoldDeleteUnread, p))
		}
		p = path
	}
	if climbs(p) {
		if hold := s.hold(HoldDeleteUp, Tilde(p, s.Places.Home)); hold.Asks() {
			return hold
		}
	}
	if call.leavesStart(p) {
		if hold := s.hold(HoldDeleteAfterCd, Tilde(p, s.Places.Home)); hold.Asks() {
			return hold
		}
	}
	for _, abs := range s.deletedAt(p, call) {
		if hold := s.placeHold(abs, p, call, sparesGit); hold.Asks() {
			return hold
		}
		targets, whole := s.matches(abs, call.Globs)
		if hold := s.matchesHold(targets[1:], abs, p, call, sparesGit); hold.Asks() {
			return hold
		}
		if !whole {
			if hold := s.TooLongHold(); hold.Asks() {
				return hold
			}
		}
	}
	return Hold{}
}

func (c Call) leavesStart(written string) bool {
	return !filepath.IsAbs(written) && c.AfterCd && (!c.Found || !strings.HasPrefix(written, foundPath))
}

func (s Spot) deletedAt(written string, call Call) []string {
	if s.Kinds.Has(HoldDeleteAfterCd.Kind()) || !climbs(written) && !call.leavesStart(written) {
		return []string{s.absolute(written)}
	}
	return s.paths(call.Place, written)
}

func (s Spot) unreadDeleteHold(p string, call Call) Hold {
	if hold := s.hold(HoldDeleteUnread, p); hold.Asks() {
		return hold
	}
	start := readableStart(p, s.Places.Home)
	if start == "" {
		return Hold{}
	}
	folder, name := filepath.Split(start)
	folders := s.withReal(s.paths(call.Place, folder))
	if s.mayNameOwn(folders, name) || slices.ContainsFunc(folders, func(folder string) bool { return s.ownPlaces().touchOwn(filepath.Join(folder, name)) }) {
		return s.hold(HoldMayDeleteOwn, p)
	}
	return Hold{}
}

func (s Spot) mayNameOwn(folders []string, name string) bool {
	own := s.ownPlaces()
	return slices.ContainsFunc(folders, own.OwnFolder) || name != "" && slices.ContainsFunc(own.Own, func(dir string) bool {
		return slices.ContainsFunc(folders, func(folder string) bool {
			rel, err := filepath.Rel(FoldName(folder), FoldName(dir))
			return err == nil && strings.HasPrefix(rel, FoldName(name))
		})
	})
}

func (s Spot) matchesHold(targets []string, abs, written string, call Call, sparesGit func(start string) bool) Hold {
	judged, own := "", s.ownPlaces()
	for _, target := range targets {
		folder := filepath.Dir(target)
		alike := !entersFolder(written) && !SameName(filepath.Base(target), ".git") && !own.touchOwn(target)
		if alike && folder == judged {
			if !s.Effort.Spend(1) {
				return s.ExhaustedHold()
			}
			continue
		}
		if !s.Effort.Spend(deleteSteps) {
			return s.ExhaustedHold()
		}
		if hold := s.placeHold(target, s.matchedName(written, abs, target), call, sparesGit); hold.Asks() {
			return hold
		}
		if alike {
			judged = folder
		}
	}
	return Hold{}
}

func (s Spot) placeHold(abs, p string, call Call, sparesGit func(start string) bool) Hold {
	enters := entersFolder(p)
	places, whole := s.reaches(abs, enters)
	for _, path := range places {
		if root, inside := s.projectOf(path); inside && gitFolder(root, path, call.Globs, func() bool { return sparesGit != nil && sparesGit(p) }) {
			if hold := s.hold(HoldDeleteGit, Tilde(p, s.Places.Home)); hold.Asks() {
				return hold
			}
			break
		}
	}
	reached := slices.DeleteFunc(slices.Clone(places), func(path string) bool { return s.realPlace(path, enters) != path })
	if slices.ContainsFunc(reached, func(path string) bool {
		_, inside := s.projectOf(path)
		return !inside && !s.inTemp(path)
	}) {
		if hold := s.hold(HoldDeleteOutside, Tilde(p, s.Places.Home)); hold.Asks() {
			return hold
		}
	}
	if !whole || slices.ContainsFunc(append(slices.Clone(reached), abs), func(path string) bool { return s.mayLeadAway(path, enters) }) {
		if hold := s.UnfinishedHold(); hold.Asks() {
			return hold
		}
		if hold := s.hold(HoldDeleteMadeLink, Tilde(p, s.Places.Home)); hold.Asks() {
			return hold
		}
	}
	if slices.ContainsFunc(reached, s.ownPlaces().touchOwn) {
		return s.hold(HoldDeleteOwn, Tilde(p, s.Places.Home))
	}
	return Hold{}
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
	if below, own := strings.CutPrefix(path, ownTempPlace); own {
		return "$" + below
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
		if root != "" && s.inside(path, root) {
			return root, true
		}
	}
	return "", false
}

func (s Spot) inside(path, folder string) bool {
	if spelledWithin(path, folder) {
		return true
	}
	if !within(path, folder) {
		return false
	}
	_, same := s.Places.respelled(path, []string{folder})
	return same
}

func same(a, b string) bool {
	if plainASCII(a) && plainASCII(b) {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return foldedPath(a) == foldedPath(b)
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

func (s Spot) gitHold(args []string, call Call) Hold {
	if !s.Effort.Spend(1 + len(args)) {
		return s.ExhaustedHold()
	}
	written := args
	addsWords := call.Args.Kind != InputNone && len(call.Replaced) == 0
	if addsWords {
		args = append(slices.Clone(args), AddedWord(foundPath), AddedWord(foundPath), AddedWord(foundPath))
	}
	unread := func(word string) Hold {
		if added(word) && addsWords {
			return s.hold(HoldGitUnread, call.shown(call.Wrapper))
		}
		return s.hold(HoldGitUnread, word)
	}
	options, at := gitOwnOptions(args)
	placed, typed := call, call.shown(call.Words)
	for _, o := range options {
		switch o.name {
		case gitFolderFlag:
			call.Place = call.entersAsWritten(o.value)
		case gitSettingFlag, gitSettingFromEnv:
			if hold := s.gitSettingHold(o); hold.Asks() {
				return hold
			}
		default:
			if Unread(o.words[0]) && !slices.Contains(gitPlaces, o.name) {
				if hold := unread(o.words[0]); hold.Asks() {
					return hold
				}
			}
		}
	}
	if at >= len(args) {
		return Hold{}
	}
	sub, rest := args[at], args[at+1:]
	if Unread(sub) {
		if hold := unread(sub); hold.Asks() {
			return hold
		}
		if at >= len(written) {
			return Hold{}
		}
		placed.Words = slices.Concat(call.Words[:1], written[:at], written[at+1:])
		return cmp.Or(s.BuiltinHold([][]string{placed.Words}), s.gitHold(placed.Words[1:], placed)).about(typed)
	}
	subject := "git " + call.shown(written[min(at, len(written)):])
	if slices.Contains(gitReadsWords, sub) {
		if at := slices.IndexFunc(rest, func(a string) bool {
			return Unread(a) && (!added(a) || strings.HasPrefix(Written(a), "-"))
		}); at >= 0 {
			if hold := unread(rest[at]); hold.Asks() {
				return hold
			}
		}
	}
	given := readGit(sub, rest)
	if gitRunners[sub].runs(given) {
		if hold := s.hold(HoldGitProgram, subject); hold.Asks() {
			return hold
		}
	}
	if hold := s.writesHold(slices.Values(gitOutputs(sub, given)), call); hold.Asks() {
		return hold
	}
	if hold := s.checkedOutHold(sub, options, given, call); hold.Asks() {
		return hold
	}
	loses := func(reason asks.Reason) Hold {
		return cmp.Or(s.hold(reason, subject), s.gitTreeHold(sub, options, given, call).about(typed))
	}
	switch sub {
	case "config":
		return s.gitConfigHold(rest, subject, call, unread)
	case "init", "clone":
		if given.has(gitSetupConfig...) {
			return s.hold(HoldWriteGit, subject)
		}
	case "push":
		return s.hold(HoldGitPush, subject)
	case "lfs", "subtree":
		if verb := wordAt(given.operands, 0); Unread(verb) {
			if hold := unread(verb); hold.Asks() {
				return hold
			}
			if slices.Contains(given.operands, "push") {
				return s.hold(HoldGitPush, subject)
			}
		}
	case "reset":
		if given.has("--hard") {
			return loses(HoldGitReset)
		}
	case "clean":
		if !given.keeps("-n", "--dry-run") {
			return loses(HoldGitClean)
		}
	case "checkout":
		named := len(given.operands)
		if addsWords {
			named -= len(args) - len(written) - 1
		}
		if given.paths || given.has(gitDiscards...) || !given.keeps(gitCreates...) && (named > 1 || slices.ContainsFunc(given.operands, neverBranch)) {
			return loses(HoldGitDiscard)
		}
	case "switch":
		if given.has("-f", "--force", "--discard-changes") {
			return loses(HoldGitDiscard)
		}
	case "restore":
		if !given.has("-S", "--staged") || given.has("-W", "--worktree") {
			return loses(HoldGitDiscard)
		}
	case "stash":
		switch first := wordAt(rest, 0); {
		case added(first):
			return unread(first)
		case first == "drop" || first == "clear":
			return loses(HoldGitStash)
		}
	case "branch":
		if given.has("-D") || given.has("-d", "--delete") && given.has("-f", "--force") {
			return s.hold(HoldGitBranch, subject)
		}
	}
	return s.gitTreeHold(sub, options, given, call).about(typed)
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

func (s Spot) gitConfigHold(args []string, subject string, call Call, unread func(word string) Hold) Hold {
	var file, unclear string
	var global, blob, reads, writes bool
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
		case shortened(a, gitNegation+"file"):
			file = ""
		case shortened(a, gitNegation+"blob"):
			blob = false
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
		case a == "--blob":
			blob = true
			i++
		case slices.Contains(gitConfigReads, a):
			reads = true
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
	reads = reads || blob
	settled := reads || wordAt(args, 0) == wordAt(ops, 0)
	if len(ops) > 0 {
		if verbWrites, ok := gitConfigVerbs[ops[0]]; ok {
			writes, reads = verbWrites, !verbWrites
		}
	}
	if reads && !writes && settled {
		return Hold{}
	}
	if unclear != "" {
		if hold := unread(unclear); hold.Asks() {
			return hold
		}
	}
	if !writes && len(ops) < 2 || file == "-" {
		return Hold{}
	}
	if Unread(file) {
		if hold := s.hold(HoldGitUnread, subject); hold.Asks() {
			return hold
		}
	}
	switch {
	case file != "":
		return s.WriteHold(Write{Path: file, Place: call.Place, Globs: call.Globs})
	case global:
		return s.hold(HoldWriteSettings, subject)
	}
	return s.hold(HoldWriteGit, subject)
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

func (s Spot) releaseHold(call Call) Hold {
	ops := operands(call.Words[1:])
	at := slices.Index(ops, "release") + 1
	if call.feeds(ops) || at > 0 && call.feeds(ops[at:]) {
		if hold := s.hold(HoldUnreadCommand, call.shown(call.Words)); hold.Asks() {
			return hold
		}
	}
	if at > 0 && slices.Contains(ops[at:], "create") {
		return s.hold(HoldPublish, call.shown(call.Words))
	}
	return Hold{}
}

func (s Spot) publishHold(name string, call Call) Hold {
	words := call.Words
	ops := operands(words[1:])
	if call.feeds(ops) || len(ops) > 0 && Unread(ops[0]) {
		if hold := s.hold(HoldUnreadCommand, call.shown(words)); hold.Asks() {
			return hold
		}
	}
	if slices.ContainsFunc(ops, func(a string) bool { return slices.Contains(publishers[name], a) }) {
		return s.hold(HoldPublish, call.shown(words))
	}
	return Hold{}
}

func (s Spot) ddHold(call Call) Hold {
	for _, a := range call.Words[1:] {
		value, ok := strings.CutPrefix(opening(a), "of=")
		if !ok {
			continue
		}
		if Unread(a) || s.leadsToDevice(value, call) {
			return s.hold(HoldDisk, call.shown(call.Words))
		}
	}
	return Hold{}
}

func (s Spot) leadsToDevice(target string, call Call) bool {
	places := s.paths(call.Place, target)
	return slices.ContainsFunc(s.withReal(slices.Clone(places)), func(path string) bool { return within(path, deviceFolder) }) &&
		!slices.ContainsFunc(places, func(path string) bool { return slices.Contains(quietDevices, filepath.Clean(path)) })
}

func (s Spot) writesHold(paths iter.Seq[string], call Call) Hold {
	for path := range paths {
		if hold := s.WriteHold(Write{Path: path, Place: call.Place, Globs: call.Globs, Implied: path == currentFolder && !slices.Contains(call.Words, currentFolder)}); hold.Asks() {
			return hold
		}
	}
	return Hold{}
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

func (s Spot) WriteHold(w Write) Hold {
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
		return s.ExhaustedHold()
	}
	candidates, all := s.writtenAt(w, w.Path), true
	for _, path := range candidates {
		found, whole := s.matchesMade(path, w.Globs)
		if all = whole && s.Effort.Spend(len(found)*matchSteps); !all {
			break
		}
		candidates = append(candidates, s.withReal(found[1:])...)
	}
	candidates = slices.DeleteFunc(candidates, inOwnTemp)
	if slices.ContainsFunc(candidates, s.ownPlaces().OwnFolder) {
		if hold := s.hold(HoldWriteOwn, Tilde(w.Path, s.Places.Home)); hold.Asks() {
			return hold
		}
	}
	if !all {
		if hold := s.TooLongHold(); hold.Asks() {
			return hold
		}
	}
	if at := slices.IndexFunc(candidates, s.gitRunsWritten); at >= 0 {
		if s.Places.TooLong != nil && s.Places.TooLong(candidates[at]) {
			if hold := s.TooLongHold(); hold.Asks() {
				return hold
			}
		}
		if hold := s.hold(HoldWriteGit, Tilde(w.Path, s.Places.Home)); hold.Asks() {
			return hold
		}
	}
	homes := s.spellings(s.Places.Home)
	at := slices.IndexFunc(candidates, func(path string) bool {
		return slices.ContainsFunc(homes, func(home string) bool { return HomeSettings(path, home) })
	})
	if at >= 0 {
		written := w.Path
		if w.Implied {
			written = candidates[at]
		}
		if hold := s.hold(settings, Tilde(written, s.Places.Home)); hold.Asks() {
			return hold
		}
	}
	if w.Lost && !filepath.IsAbs(w.Path) {
		return s.hold(HoldFolders, Tilde(w.Path, s.Places.Home))
	}
	return Hold{}
}

func (s Spot) writtenAt(w Write, path string) []string {
	return s.withReal(s.paths(w.Place, path))
}

func (s Spot) withReal(paths []string) []string {
	if s.onDisk == nil {
		return paths
	}
	for i := 0; i < len(paths); i++ {
		reached, _ := s.reaches(paths[i], true)
		for _, place := range slices.Concat(reached[1:], s.throughCarried(paths[i])) {
			if !slices.Contains(paths, place) {
				paths = append(paths, place)
			}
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

func (s Spot) unreadWriteHold(w Write) Hold {
	if hold := s.changedListHold([]string{w.Path}, w.Listed, Call{Place: w.Place, Globs: w.Globs}); hold.Asks() {
		return hold
	}
	start := readableStart(w.Path, s.Places.Home)
	if start == "" && (!w.AfterCd || runsProcess(w.Path)) {
		return Hold{}
	}
	if !s.Effort.Spend(w.steps(w.Path)) {
		return s.ExhaustedHold()
	}
	folder, name := filepath.Split(start)
	homes := s.spellings(s.Places.Home)
	places := s.paths(w.Place, folder)
	if start == "" {
		places = places[1:]
	}
	places = s.withReal(places)
	if slices.ContainsFunc(places, s.ownPlaces().OwnFolder) {
		if hold := s.hold(HoldMayWriteOwn, w.Path); hold.Asks() {
			return hold
		}
	}
	for _, path := range places {
		if s.Places.GitRunsFile(path) {
			if hold := s.hold(HoldMayWriteGit, w.Path); hold.Asks() {
				return hold
			}
		}
		if slices.ContainsFunc(homes, func(home string) bool {
			return HomeSettings(path, home) || same(path, home) && strings.HasPrefix(name, ".")
		}) {
			if hold := s.hold(HoldWriteUnnamed, w.Path); hold.Asks() {
				return hold
			}
		}
	}
	if s.mayNameOwn(places, name) {
		return s.hold(HoldMayWriteOwn, w.Path)
	}
	return Hold{}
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

func HomeSettings(path, home string) bool {
	if path == "" || home == "" || !within(path, home) {
		return false
	}
	rel, err := filepath.Rel(FoldName(filepath.Clean(home)), FoldName(filepath.Clean(path)))
	return err == nil && rel != "." && strings.HasPrefix(rel, ".")
}

func (s Spot) PipeHold(steps []Step) Hold {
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
					return s.hold(HoldDownloadShell, from.By+" | "+name)
				}
			}
			if p, ok := command.program(); ok && p.fromInput && !namesUnclearly(p.script) {
				return s.hold(HoldDownloadProgram, from.By+" | "+name)
			}
		}
	}
	return Hold{}
}

func foldedPath(path string) string {
	return filepath.Clean(FoldName(filepath.Clean(path)))
}

func namedBelow(path, folder string) bool {
	below, inside := strings.CutPrefix(path, folder)
	below, separated := strings.CutPrefix(below, string(filepath.Separator))
	return folder != "" && inside && separated && filepath.IsLocal(below) && plainASCII(below)
}

func within(path, folder string) bool {
	return spelledWithin(path, folder) || exactlyWithin(foldedPath(path), foldedPath(folder))
}

func spelledWithin(path, folder string) bool {
	return namedBelow(path, folder) || exactlyWithin(path, folder)
}

func exactlyWithin(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && filepath.IsLocal(rel)
}
