package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	detailSeparator     = "; "
	autopilotAsks       = "autopilot asks: "
	HoldUnreadable      = autopilotAsks + "can't read this command clearly"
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
	HoldGitUnread       = autopilotAsks + "a git word Zest can't read"
	HoldWriteSettings   = autopilotAsks + "it writes to a settings file in your home folder"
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
	maxSubjectRunes     = 80
	subjectHeadRunes    = 24
)

var HoldNesting = autopilotAsks + "it has " + DenyNestingDetail

var builtinAsk = []Entry{PrefixEntry("sudo"), PrefixEntry("doas"), PrefixEntry("su"), PrefixEntry("git", "push"), PrefixEntry(zestProgram, "extension")}

var (
	tempFolders         = []string{"/tmp", "/private/tmp"}
	fileWriters         = []string{"tee", "cp", "mv", "install", "ln", "rsync", "truncate", "sed", "perl"}
	downloaders         = []string{"curl", "wget"}
	publishers          = map[string][]string{"npm": {"publish"}, "pnpm": {"publish"}, "yarn": {"publish"}, "cargo": {"publish"}, "docker": {"push"}}
	quietDevices        = []string{"/dev/null", "/dev/stdout", "/dev/stderr"}
	globChars           = "*?["
	gitValueFlags       = []string{gitFolderFlag, "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env", "--exec-path", "--list-cmds", "--attr-source"}
	gitDiscards         = []string{"--", ".", "-f", "--force", "-p", "--patch", "--ours", "--theirs"}
	gitReadsWords       = []string{"push", "reset", "clean", "restore", "stash", "branch", "config"}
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
	Folders  []string
	RealPath func(path string) (string, bool)
	IsFolder func(path string) bool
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
	if slices.ContainsFunc(calls, selfGrant) {
		return selfGrantWhy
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

func (s Spot) CallHold(commands []Call) string {
	for _, call := range commands {
		if Unread(call.Words[0]) {
			return HoldOn(HoldUnreadCommand, call.Words[0])
		}
		if hold := s.commandHold(ProgramKey(call.Words[0]), call); hold != "" {
			return hold
		}
	}
	return ""
}

func (s Script) Hold() string {
	switch {
	case strings.Contains(s.Text, unreadMark):
		return HoldOn(HoldUnreadCommand, s.Text)
	case s.HoldsReplaced(s.Text) && s.Values[ReplacedValues].Kind == InputDownload:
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
	switch {
	case fed && call.Open:
		return HoldOn(HoldUnreadCommand, shown(words))
	case deletesOnly(name, args):
		if fed {
			return HoldOn(HoldDeleteInput, shown(words))
		}
		return s.deletes(operands(args), call, nil)
	case name == "find":
		return s.findHold(call)
	case name == "git":
		return s.gitHold(args, call)
	case name == "gh":
		if at := slices.Index(args, "release"); at >= 0 && slices.Contains(args[at+1:], "create") {
			return HoldOn(HoldPublish, shown(words))
		}
	case publishers[name] != nil:
		return publishHold(name, words)
	case strings.HasPrefix(name, "mkfs"):
		return HoldOn(HoldDisk, shown(words))
	case name == "dd":
		if hold := ddHold(words); hold != "" {
			return hold
		}
		return s.writesHold(ddTargets(args), call)
	case slices.Contains(fileWriters, name):
		deleted, deletes := deletedBy(name, args)
		if fed && deletes {
			return HoldOn(HoldDeleteInput, shown(words))
		}
		if hold := s.deletes(deleted, call, nil); hold != "" {
			return hold
		}
		return s.writesHold(writeTargets(name, args), call)
	case slices.Contains(shells, name):
		script, ok := shellScript(args)
		if ok && (Unread(script) || openFile(script)) || slices.Contains(foreignShells, name) && takesShellText(args) {
			return HoldOn(HoldUnreadCommand, shown(words))
		}
		if (call.Stdin.Kind != InputNone || fed) && shellReadsInput(args) {
			return HoldOn(HoldStdinScript, shown(words))
		}
	}
	return ""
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
	return name == "rm" || name == "rmdir" || name == "unlink" || name == "shred" && shredRemoves(args)
}

func takesShellText(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		option, _, _ := strings.Cut(a, "=")
		return slices.Contains(shellLongTexts, option) || shortFlag(a, 'c') || shortFlag(a, 'C')
	})
}

func (s Spot) deletes(paths []string, call Call, sparesGit func(start string) bool) string {
	for _, p := range paths {
		if Unread(p) {
			return HoldOn(HoldDeleteUnread, p)
		}
		if slices.Contains(strings.Split(filepath.ToSlash(p), "/"), "..") {
			return HoldOn(HoldDeleteUp, Tilde(p, s.Places.Home))
		}
		abs := filepath.Clean(p)
		if !filepath.IsAbs(p) {
			if call.AfterCd && (!call.Found || !strings.HasPrefix(p, foundPath)) {
				return HoldOn(HoldDeleteAfterCd, Tilde(p, s.Places.Home))
			}
			abs = filepath.Join(s.Root, p)
		}
		reached := s.deleted(abs, p)
		for _, path := range []string{abs, reached} {
			if root, inside := s.projectOf(path); inside && gitFolder(root, path, func() bool { return sparesGit != nil && sparesGit(p) }) {
				return HoldOn(HoldDeleteGit, Tilde(p, s.Places.Home))
			}
		}
		if _, inside := s.projectOf(reached); inside {
			continue
		}
		if !slices.ContainsFunc(tempFolders, func(t string) bool { return within(reached, t) && !same(reached, t) }) {
			return HoldOn(HoldDeleteOutside, Tilde(p, s.Places.Home))
		}
	}
	return ""
}

func (s Spot) deleted(abs, written string) string {
	if s.RealPath == nil {
		return abs
	}
	if strings.HasSuffix(filepath.ToSlash(written), "/") {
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
			return filepath.ToSlash(rel)
		}
	}
	return Tilde(path, home)
}

func Tilde(path, home string) string {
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

func gitFolder(root, path string, spared func() bool) bool {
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
	return strings.HasPrefix(first, ".") && strings.ContainsAny(first, globChars)
}

func (s Spot) gitHold(args []string, call Call) string {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case Unread(a):
			return HoldOn(HoldGitUnread, a)
		case slices.Contains(gitValueFlags, a):
			call.AfterCd = call.AfterCd || a == gitFolderFlag
			i += 2
			continue
		case strings.HasPrefix(a, "-"):
			i++
			continue
		}
		break
	}
	if i >= len(args) {
		return ""
	}
	sub, rest := args[i], args[i+1:]
	subject := "git " + shown(args[i:])
	if slices.Contains(gitReadsWords, sub) {
		if at := slices.IndexFunc(rest, Unread); at >= 0 {
			return HoldOn(HoldGitUnread, rest[at])
		}
	}
	switch sub {
	case "config":
		return s.gitConfigHold(rest, subject, call)
	case "init", "clone":
		if slices.ContainsFunc(rest, func(a string) bool {
			return slices.ContainsFunc(gitSetupConfig, func(f string) bool { return a == f || strings.HasPrefix(a, f+"=") })
		}) {
			return HoldOn(HoldWriteGit, subject)
		}
	case "push":
		return HoldOn(HoldGitPush, subject)
	case "reset":
		if slices.Contains(rest, "--hard") {
			return HoldOn(HoldGitReset, subject)
		}
	case "clean":
		if !slices.ContainsFunc(rest, func(a string) bool { return a == "--dry-run" || shortFlag(a, 'n') }) {
			return HoldOn(HoldGitClean, subject)
		}
	case "checkout":
		if slices.ContainsFunc(rest, func(a string) bool { return slices.Contains(gitDiscards, a) }) {
			return HoldOn(HoldGitDiscard, subject)
		}
	case "switch":
		if slices.ContainsFunc(rest, func(a string) bool { return a == "-f" || a == "--force" || a == "--discard-changes" }) {
			return HoldOn(HoldGitDiscard, subject)
		}
	case "restore":
		staged := slices.ContainsFunc(rest, func(a string) bool { return a == "--staged" || shortFlag(a, 'S') })
		worktree := slices.ContainsFunc(rest, func(a string) bool { return a == "--worktree" || shortFlag(a, 'W') })
		if !staged || worktree {
			return HoldOn(HoldGitDiscard, subject)
		}
	case "stash":
		if ops := operands(rest); len(ops) > 0 && (ops[0] == "drop" || ops[0] == "clear") {
			return HoldOn(HoldGitStash, subject)
		}
	case "branch":
		deletes := slices.ContainsFunc(rest, func(a string) bool { return a == "--delete" || shortFlag(a, 'd') })
		forced := slices.ContainsFunc(rest, func(a string) bool { return a == "--force" || shortFlag(a, 'f') })
		if slices.ContainsFunc(rest, func(a string) bool { return shortFlag(a, 'D') }) || deletes && forced {
			return HoldOn(HoldGitBranch, subject)
		}
	}
	return ""
}

func gitFolders(args []string) []string {
	var out []string
	for i := 0; i+1 < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		if args[i] == gitFolderFlag {
			out = append(out, args[i+1])
		}
		if slices.Contains(gitValueFlags, args[i]) {
			i++
		}
	}
	return out
}

func (s Spot) gitConfigHold(args []string, subject string, call Call) string {
	var file string
	var global, reads, writes bool
	var ops []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--global":
			global = true
		case a == "-f" || a == "--file":
			if i+1 < len(args) {
				file = args[i+1]
			}
			i++
		case strings.HasPrefix(a, "--file="):
			file = strings.TrimPrefix(a, "--file=")
		case slices.Contains(gitConfigReads, a):
			reads = true
			if a == "--blob" {
				i++
			}
		case slices.Contains(gitConfigWrites, a):
			writes = true
		case slices.Contains(gitConfigValueFlags, a):
			i++
		case strings.HasPrefix(a, "-"):
		default:
			ops = append(ops, a)
		}
	}
	if len(ops) > 0 {
		if verbWrites, ok := gitConfigVerbs[ops[0]]; ok {
			writes, reads = verbWrites, !verbWrites
		}
	}
	if reads && !writes || !writes && len(ops) < 2 {
		return ""
	}
	switch {
	case file == "-":
		return ""
	case file != "":
		return s.WriteHold(Write{Path: file, AfterCd: call.AfterCd})
	case global:
		return HoldOn(HoldWriteSettings, subject)
	}
	return HoldOn(HoldWriteGit, subject)
}

func shortFlag(arg string, flag rune) bool {
	return len(arg) > 1 && arg[0] == '-' && arg[1] != '-' && strings.ContainsRune(arg[1:], flag)
}

func publishHold(name string, words []string) string {
	ops := operands(words[1:])
	if len(ops) > 0 && Unread(ops[0]) {
		return HoldOn(HoldUnreadCommand, shown(words))
	}
	if slices.ContainsFunc(ops, func(a string) bool { return slices.Contains(publishers[name], a) }) {
		return HoldOn(HoldPublish, shown(words))
	}
	return ""
}

func ddHold(words []string) string {
	for _, a := range words[1:] {
		value, ok := strings.CutPrefix(Written(a), "of=")
		if !ok {
			continue
		}
		if Unread(a) || strings.HasPrefix(value, "/dev/") && !slices.Contains(quietDevices, value) {
			return HoldOn(HoldDisk, shown(words))
		}
	}
	return ""
}

func (s Spot) writesHold(paths []string, call Call) string {
	for _, path := range paths {
		if hold := s.WriteHold(Write{Path: path, AfterCd: call.AfterCd}); hold != "" {
			return hold
		}
	}
	return ""
}

func shredRemoves(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return a == "--remove" || strings.HasPrefix(a, "--remove=") || shortFlag(a, 'u')
	})
}

func inPlace(name string, args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return shortFlag(a, 'i') || name == "sed" && (a == "--in-place" || strings.HasPrefix(a, "--in-place="))
	})
}

func ddTargets(args []string) []string {
	var out []string
	for _, a := range args {
		if value, ok := strings.CutPrefix(Written(a), "of="); ok && !Unread(a) {
			out = append(out, value)
		}
	}
	return out
}

func deletedBy(name string, args []string) ([]string, bool) {
	switch name {
	case "mv":
		return moveSources(args), true
	case "rsync":
		ops := operands(args)
		sources := slices.Contains(args, "--remove-source-files")
		extras := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--delete") })
		if len(ops) < 2 {
			return nil, sources || extras
		}
		var out []string
		if sources {
			out = append(out, ops[:len(ops)-1]...)
		}
		if extras {
			out = append(out, ops[len(ops)-1])
		}
		return out, sources || extras
	}
	return nil, false
}

func moveSources(args []string) []string {
	ops := operands(args)
	if slices.ContainsFunc(args, func(a string) bool { return a == "-t" || strings.HasPrefix(a, "--target-directory=") }) {
		_, sources := targetFolder(args, ops)
		return sources
	}
	if len(ops) < 2 {
		return nil
	}
	return ops[:len(ops)-1]
}

func targetFolder(args, ops []string) (string, []string) {
	folder := ""
	for i, a := range args {
		switch {
		case a == "-t" && i+1 < len(args):
			folder = args[i+1]
		case strings.HasPrefix(a, "--target-directory="):
			folder = strings.TrimPrefix(a, "--target-directory=")
		}
	}
	if folder == "" {
		if len(ops) < 2 {
			return "", nil
		}
		return ops[len(ops)-1], ops[:len(ops)-1]
	}
	return folder, slices.DeleteFunc(slices.Clone(ops), func(a string) bool { return a == folder })
}

func writeTargets(name string, args []string) []string {
	ops := operands(args)
	switch name {
	case "tee":
		return ops
	case "truncate":
		return valueOperands(args, "-s", "-r")
	case "sed", "perl":
		if inPlace(name, args) {
			return ops
		}
		return nil
	case "install":
		if slices.ContainsFunc(args, func(a string) bool { return a == "--directory" || shortFlag(a, 'd') }) {
			return ops
		}
	}
	folder, sources := targetFolder(args, ops)
	if folder == "" {
		return nil
	}
	targets := []string{folder}
	if Unread(folder) {
		return targets
	}
	for _, src := range sources {
		if !Unread(src) {
			targets = append(targets, filepath.Join(folder, filepath.Base(src)))
		}
	}
	return targets
}

func valueOperands(args []string, valueFlags ...string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return append(out, args[i+1:]...)
		case slices.Contains(valueFlags, a):
			i++
		case len(a) > 1 && a[0] == '-':
		default:
			out = append(out, a)
		}
	}
	return out
}

func shellScript(args []string) (string, bool) {
	for _, a := range args {
		switch {
		case a == "-c" || a == "-s" || shortFlag(a, 'c') || shortFlag(a, 's'):
			return "", false
		case a == "--":
			continue
		case strings.HasPrefix(Written(a), "-") || strings.HasPrefix(Written(a), "+"):
			continue
		}
		return a, true
	}
	return "", false
}

func shellReadsInput(args []string) bool {
	for _, a := range args {
		switch {
		case a == "-s":
			return true
		case shortFlag(a, 'c'):
			return false
		case a == "--" || slices.Contains(stdinNames, a):
			return true
		case strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+"):
			continue
		}
		return false
	}
	return true
}

func (s Spot) WriteHold(w Write) string {
	if Unread(w.Path) {
		return ""
	}
	candidates := []string{filepath.Clean(w.Path)}
	if !filepath.IsAbs(w.Path) {
		candidates = []string{filepath.Join(s.Root, w.Path)}
		if w.AfterCd {
			for _, folder := range s.Folders {
				candidates = append(candidates, filepath.Join(folder, w.Path))
			}
		}
	}
	if s.RealPath != nil {
		for _, path := range candidates {
			if real, ok := s.RealPath(path); ok && real != path {
				candidates = append(candidates, real)
			}
		}
	}
	if slices.ContainsFunc(candidates, GitRunsFile) {
		return HoldOn(HoldWriteGit, Tilde(w.Path, s.Places.Home))
	}
	homes := s.spellings(s.Places.Home)
	if slices.ContainsFunc(candidates, func(path string) bool {
		return slices.ContainsFunc(homes, func(home string) bool { return HomeSettings(path, home) })
	}) {
		return HoldOn(HoldWriteSettings, Tilde(w.Path, s.Places.Home))
	}
	var own Places
	for _, dir := range s.Places.Own {
		own.Own = append(own.Own, s.spellings(dir)...)
	}
	if slices.ContainsFunc(candidates, own.OwnFolder) {
		return HoldOn(HoldWriteOwn, Tilde(w.Path, s.Places.Home))
	}
	return ""
}

func (s Spot) spellings(path string) []string {
	out := []string{path}
	if path == "" || s.RealPath == nil {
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

func PipeHold(calls []Call) string {
	for _, call := range calls {
		for _, command := range Reach(call).Commands {
			from := command.Stdin.Or(command.Args)
			if from.Kind != InputDownload || from.By == "" {
				continue
			}
			name := ProgramKey(command.Words[0])
			if command.runByUV() {
				name = "uv"
			}
			if slices.Contains(shells, name) {
				return HoldOn(HoldDownloadShell, from.By+" | "+name)
			}
			if p, ok := command.program(); ok && p.fromInput {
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
		HoldDeleteOutside, HoldDeleteGit, HoldDeleteAfterCd, HoldDeleteUp, HoldDeleteUnread, HoldDeleteInput, HoldDeleteLinks,
		HoldSelfGrant, HoldGitReset, HoldGitClean, HoldGitDiscard, HoldGitStash, HoldGitBranch, HoldGitUnread,
		HoldWriteSettings, HoldEditSettings, HoldWriteGit, HoldEditGit, HoldEditSecret, HoldWriteOwn, HoldEditOwn, HoldEditReadOnly, HoldDownloadShell, HoldDownloadProgram, HoldPublish, HoldDisk,
		HoldUnreadCommand, HoldStdinScript, HoldStdinProgram, HoldReadSecret, HoldSearchSecret, HoldUnreadable, HoldNesting, AsksReviewer, AsksRepeat,
	}
	out := make([]string, 0, len(builtinAsk)+len(fixed))
	for _, e := range builtinAsk {
		out = append(out, autopilotAsks+strings.Join(e.Words, " ")+alwaysAsks)
	}
	return append(out, fixed...)
}
