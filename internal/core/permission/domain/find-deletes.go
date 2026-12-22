package domain

import (
	"path"
	"slices"
	"strings"
)

type verdict int

const (
	never verdict = iota
	maybe
	surely
)

func certainty(sure bool) verdict {
	if sure {
		return surely
	}
	return maybe
}

var (
	findValueTests = []string{
		"-amin", "-anewer", "-atime", "-cmin", "-cnewer", "-context", "-ctime", "-flags", "-fls", "-fprint", "-fprint0", "-fstype", "-gid", "-group",
		"-ilname", "-inum", "-iregex", "-links", "-lname", "-mmin", "-mtime", "-newer", "-perm", "-printf", "-regex", "-samefile", "-size",
		"-uid", "-used", "-user", "-xattrname", "-xtype", "-Bmin", "-Btime", "-Bnewer",
	}
	findSettings   = []string{"-maxdepth", "-mindepth", "-regextype", "-files0-from"}
	findDepthFirst = []string{"-delete", "-depth", "-d"}

	gitOwnNames = []string{
		".git", "HEAD", "ORIG_HEAD", "FETCH_HEAD", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "REBASE_HEAD", "AUTO_MERGE", "MERGE_MSG", "MERGE_MODE", "MERGE_RR",
		"SQUASH_MSG", "COMMIT_EDITMSG", "TAG_EDITMSG", "BISECT_LOG", "BISECT_START", "BISECT_TERMS", "config", "config.worktree", "description", "index", "index.lock",
		"packed-refs", "shallow", "hooks", "info", "logs", "objects", "refs", "modules", "worktrees", "branches", "lfs", "rr-cache", "sequencer", "rebase-merge",
		"rebase-apply", "pack", "packs", "heads", "tags", "remotes", "notes", "stash", "origin", "upstream", "exclude", "attributes", "grafts", "sparse-checkout",
		"alternates", "commit-graph", "commit-graphs", "multi-pack-index", "gitdir", "commondir", "locked", "main", "master", "develop", "trunk", "tmp_obj_x", "x.sample", "x.pack", "x.idx", "x.rev",
		"x.bitmap", "x.keep", "x.promisor", "x.mtimes", "x.graph", "x.lock",
		"applypatch-msg", "commit-msg", "fsmonitor-watchman", "post-applypatch", "post-checkout", "post-commit", "post-merge", "post-receive", "post-rewrite",
		"post-update", "pre-applypatch", "pre-auto-gc", "pre-commit", "pre-merge-commit", "pre-push", "pre-rebase", "pre-receive", "prepare-commit-msg",
		"push-to-checkout", "reference-transaction", "sendemail-validate", "update",
	}
	gitProbes = []string{
		"", "/HEAD", "/config", "/index", "/packed-refs", "/hooks/pre-commit", "/objects/3f/9c1d2e", "/objects/pack/x.pack", "/refs/heads/main", "/logs/HEAD",
	}
)

func findSparesGit(args []string, start string) bool {
	_, end := findStarts(args)
	expr := args[end:]
	depthFirst := slices.ContainsFunc(expr, func(a string) bool { return slices.Contains(findDepthFirst, a) })
	walk := func(at string, isStart bool) findWalk {
		w := findWalk{words: expr, start: start, at: at, isStart: isStart}
		w.either(surely)
		if w.next < len(w.words) {
			w.deletes = true
		}
		return w
	}
	if path.Clean(start) != "." && startIsFound(expr) && walk(start, true).deletes {
		return false
	}
	for _, folder := range gitFoldersFrom(start) {
		for _, probe := range gitProbes {
			w := walk(folder+probe, false)
			if w.deletes {
				return false
			}
			if probe == "" && w.pruned && !depthFirst {
				break
			}
		}
	}
	return true
}

func startIsFound(expr []string) bool {
	at := slices.Index(expr, "-mindepth")
	return at < 0 || at+1 == len(expr) || expr[at+1] == "0"
}

type findWalk struct {
	words   []string
	next    int
	start   string
	at      string
	isStart bool
	deletes bool
	pruned  bool
}

func (w *findWalk) peek() string {
	if w.next >= len(w.words) {
		return ""
	}
	return Written(w.words[w.next])
}

func (w *findWalk) either(reach verdict) verdict {
	value := w.both(reach)
	for {
		switch w.peek() {
		case "-o", "-or":
			w.next++
			value = max(value, w.both(min(reach, surely-value)))
		case ",":
			w.next++
			value = w.both(reach)
		default:
			return value
		}
	}
}

func (w *findWalk) both(reach verdict) verdict {
	value := surely
	for w.next < len(w.words) {
		switch w.peek() {
		case "-o", "-or", ",", ")":
			return value
		case "-a", "-and":
			w.next++
		default:
			value = min(value, w.one(min(reach, value)))
		}
	}
	return value
}

func (w *findWalk) one(reach verdict) verdict {
	word := w.peek()
	w.next++
	switch word {
	case "!", "-not":
		return surely - w.one(reach)
	case "(":
		value := w.either(reach)
		if w.peek() == ")" {
			w.next++
		}
		return value
	case "-name", "-iname", "-path", "-ipath", "-wholename", "-iwholename":
		return w.matches(word, w.value())
	case "-type":
		if kinds := w.value(); w.isStart && !Unread(kinds) && !strings.Contains(kinds, "d") {
			return never
		}
		return maybe
	case "-false":
		return never
	case "-true", "-print", "-print0", "-ls", "-depth", "-d", "-xdev", "-x", "-mount", "-noleaf", "-follow", "-daystart":
		return surely
	case "-prune":
		w.pruned = w.pruned || reach == surely
		return surely
	case "-delete":
		w.deletes = w.deletes || reach != never
		return maybe
	}
	switch {
	case slices.Contains(findSettings, word):
		w.next++
		return surely
	case word == "-fprintf":
		w.next += 2
	case slices.Contains(findValueTests, word) || strings.HasPrefix(word, "-newer"):
		w.next++
	case slices.Contains(findRunsCommand, word):
		if deletesFiles(w.peek()) {
			w.deletes = w.deletes || reach != never
		}
		first := w.next
		for w.next < len(w.words) && !execCloses(w.words, first, w.next) {
			w.next++
		}
		w.next++
	}
	return maybe
}

func (w *findWalk) value() string {
	if w.next >= len(w.words) {
		return UnreadWord("")
	}
	w.next++
	return w.words[w.next-1]
}

func (w *findWalk) matches(test, pattern string) verdict {
	if Unread(pattern) {
		return maybe
	}
	subject := w.at
	byName := test == "-name" || test == "-iname"
	if byName {
		subject = path.Base(w.at)
	}
	folded := globMatches(FoldName(pattern), FoldName(subject))
	switch {
	case globMatches(pattern, subject) || folded && strings.HasPrefix(test, "-i"):
		return certainty(!strings.ContainsAny(pattern, `[\`))
	case folded:
		return maybe
	case strings.Contains(pattern, `\`):
		return maybe
	case w.isStart, byName && !nameInGit(pattern), !byName && !pathInGit(pattern, w.start):
		return never
	}
	return maybe
}

func gitFoldersFrom(start string) []string {
	return slices.Compact([]string{strings.TrimRight(start, "/") + "/.git", start + "/.git"})
}

func globMatches(pattern, text string) bool {
	flat := func(s string) string { return strings.ReplaceAll(s, "/", "\x00") }
	ok, err := path.Match(flat(widened(pattern)), flat(text))
	return ok || err != nil
}

func widened(pattern string) string {
	var b strings.Builder
	for {
		open := strings.IndexByte(pattern, '[')
		if open < 0 || open+2 > len(pattern) {
			break
		}
		length := strings.IndexByte(pattern[open+2:], ']')
		if length < 0 {
			break
		}
		b.WriteString(pattern[:open] + "?")
		pattern = pattern[open+2+length+1:]
	}
	return b.String() + pattern
}

func nameInGit(pattern string) bool {
	pattern = widened(FoldName(pattern))
	if slices.ContainsFunc(gitOwnNames, func(name string) bool { return globMatches(pattern, FoldName(name)) }) {
		return true
	}
	wild := strings.ContainsAny(pattern, globChars)
	if strings.Trim(pattern, "0123456789abcdef"+globChars) == "" {
		return wild || len(pattern) == 2 || len(pattern) >= 38
	}
	return wild && mayNameBranch(pattern)
}

func mayNameBranch(pattern string) bool {
	if strings.HasPrefix(pattern, ".") || strings.Contains(pattern, "~") {
		return false
	}
	ending := pattern[strings.LastIndex(pattern, ".")+1:]
	return ending == pattern || strings.ContainsAny(ending, globChars) || strings.Trim(ending, "0123456789") == ""
}

func pathInGit(pattern, start string) bool {
	pattern = widened(FoldName(pattern))
	literal := len(pattern)
	if at := strings.IndexAny(pattern, globChars); at >= 0 {
		literal = at
	}
	if !slices.ContainsFunc(gitFoldersFrom(FoldName(start)), func(git string) bool { return leadsInto(pattern[:literal], git, literal < len(pattern)) }) {
		return false
	}
	folders := strings.Split(pattern[literal:], "/")
	if slices.ContainsFunc(gitFoldersFrom(FoldName(start)), func(git string) bool { return strings.HasPrefix(pattern[:literal], git) }) {
		return true
	}
	own := strings.Split(FoldName(start), "/")
	for i, folder := range folders {
		if i == 0 && len(folders) > 1 || folder == "" || slices.Contains(own, folder) {
			continue
		}
		if (i == len(folders)-1 || !strings.ContainsAny(folder, globChars)) && !nameInGit(folder) {
			return false
		}
	}
	return true
}

func leadsInto(literal, git string, open bool) bool {
	if rest, inside := strings.CutPrefix(literal, git); inside {
		return rest == "" || rest[0] == '/'
	}
	return open && strings.HasPrefix(git, literal)
}
