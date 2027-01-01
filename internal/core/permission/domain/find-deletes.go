package domain

import (
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	foundPath   = "{}"
	findDeletes = "-delete"
	findDepth   = "-maxdepth"
	coreDumps   = "core.[0-9]"
	findOptions = "EHLPXdsx"
	findPerStep = 64

	builtPerStep = 4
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
		"-ilname", "-inum", "-iregex", "-links", "-lname", "-mmin", "-mtime", "-newer", "-perm", "-printf", "-samefile", "-size",
		"-uid", "-used", "-user", "-xattrname", "-xtype", "-Bmin", "-Btime", "-Bnewer",
	}
	findNameTests  = []string{"-name", "-iname", "-path", "-ipath", "-wholename", "-iwholename", "-type", "-regex"}
	findSettings   = []string{findDepth, "-mindepth", "-regextype", "-files0-from"}
	findDepthFirst = []string{findDeletes, "-depth", "-d"}

	noSize = []string{"0", "0c", "0b", "0k"}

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
	foldedGitNames = foldNames(gitOwnNames)

	gitProbes = []string{
		"", "/HEAD", "/config", "/index", "/packed-refs", "/hooks/pre-commit", "/objects/3f/9c1d2e", "/objects/pack/x.pack", "/refs/heads/main", "/logs/HEAD",
	}
)

type findCommand struct {
	starts     []string
	expr       []string
	follows    bool
	depthFirst bool
	links      bool
	fromFile   bool
	context    Context
	runs       map[int][]removal
}

func readFind(args []string) findCommand {
	f := findCommand{context: Context{Found: true}}
	i := 0
	for ; i < len(args); i++ {
		letters, value, ok := findOption(args[i])
		if !ok {
			break
		}
		f.follows = f.follows || strings.ContainsAny(letters, "HL")
		f.links = f.links || strings.Contains(letters, "L")
		f.depthFirst = f.depthFirst || strings.Contains(letters, "d")
		takesPath := strings.HasSuffix(letters, "f")
		if value == "" && (takesPath || strings.HasSuffix(letters, "D")) && i+1 < len(args) {
			i++
			value = args[i]
		}
		if takesPath {
			f.starts = append(f.starts, value)
		}
	}
	if i < len(args) && args[i] == "--" {
		i++
	}
	for ; i < len(args); i++ {
		if a := Written(args[i]); strings.HasPrefix(a, "-") || a == "(" || a == "!" {
			break
		}
		f.starts = append(f.starts, args[i])
	}
	if len(f.starts) == 0 {
		f.starts = []string{"."}
	}
	f.expr = args[i:]
	f.depthFirst = f.depthFirst || slices.ContainsFunc(f.expr, func(a string) bool { return slices.Contains(findDepthFirst, a) })
	f.links = f.links || slices.Contains(f.expr, "-follow")
	f.fromFile = slices.ContainsFunc(f.expr, func(a string) bool { return strings.HasPrefix(Written(a), "-files0-from") })
	return f
}

func findOption(word string) (letters, value string, ok bool) {
	rest, dashed := strings.CutPrefix(word, "-")
	if !dashed || rest == "" {
		return "", "", false
	}
	if rest[0] == 'O' {
		return "O", rest[1:], true
	}
	for i, letter := range rest {
		switch {
		case strings.ContainsRune(findOptions, letter):
			continue
		case letter == 'D' && i+1 == len(rest), letter == 'f' && (i+1 == len(rest) || strings.ContainsAny(rest[i+1:], "/.")):
			return rest[:i+1], rest[i+1:], true
		}
		return "", "", false
	}
	return rest, "", true
}

func (s Spot) findHold(f findCommand, call Call) Hold {
	started := s.startedBy(f)
	if hold := s.findDeletesHold(f, started, call); hold.Asks() {
		return hold
	}
	if hold := s.foundWritesHold(f.starts, started, call); hold.Asks() {
		return hold
	}
	if f.runs = s.changesRun(started); len(f.runs) == 0 {
		return Hold{}
	}
	return s.changedInGitHold(fileList{find: f}, call)
}

func (s Spot) findDeletesHold(f findCommand, started map[int]Reached, call Call) Hold {
	f.runs = s.removalsRun(started)
	hold := s.foundDeletesHold(f, call)
	if slices.ContainsFunc(f.removals(), func(r removal) bool { return !r.moves }) {
		return hold
	}
	return asMove(hold)
}

func (s Spot) foundDeletesHold(f findCommand, call Call) Hold {
	removals := f.removals()
	if len(removals) == 0 {
		if f.fromFile && len(f.runs) > 0 {
			return s.hold(HoldUnreadCommand, call.shown(call.Words))
		}
		return Hold{}
	}
	if f.fromFile || call.Args.Kind != InputNone {
		if hold := s.hold(HoldDeleteInput, call.shown(call.Words)); hold.Asks() {
			return hold
		}
	}
	if f.links {
		if hold := s.hold(HoldDeleteLinks, call.shown(call.Words)); hold.Asks() {
			return hold
		}
	}
	starts := f.entered()
	if hold := s.deletes(starts, call, func(start string) bool { return f.sparesGit(s.Effort, start, s.gitIsFolder(start)) }); hold.Asks() {
		return hold
	}
	for _, r := range removals {
		for _, target := range r.targets {
			if target == foundPath || !strings.Contains(target, foundPath) {
				continue
			}
			for _, start := range f.starts {
				built := strings.ReplaceAll(target, foundPath, start)
				if !Unread(target) && !climbs(target) {
					built = cleanedPath(strings.ReplaceAll(target, foundPath, strings.TrimRight(start, "/")+"/"+foundPath))
				}
				if !s.Effort.Spend(builtSteps(target, start)) {
					return s.ExhaustedHold()
				}
				if hold := s.deletes([]string{built}, call, nil); hold.Asks() {
					return hold
				}
			}
		}
	}
	if slices.ContainsFunc(removals, func(r removal) bool { return r.takesFound() && !r.moves }) {
		if hold := s.ignoredHold(starts, call, func(start string) deletesInside { return f.deletesUnder(s.Effort, start) }); hold.Asks() {
			return hold
		}
	}
	if slices.ContainsFunc(removals, removal.buildsPaths) {
		return s.builtPathsHold(f, starts, call)
	}
	return Hold{}
}

func (f findCommand) entered() []string {
	starts := slices.Clone(f.starts)
	for i, start := range starts {
		if f.follows && !Unread(start) && path.Clean(start) != "." {
			starts[i] = strings.TrimRight(start, "/") + "/"
		}
	}
	return starts
}

func (s Spot) builtPathsHold(f findCommand, starts []string, call Call) Hold {
	if s.WalkFolder == nil {
		return Hold{}
	}
	for _, start := range starts {
		places, whole := s.matches(s.absolute(start), call.Globs)
		for _, place := range places {
			hold, seen := s.builtUnder(f, s.matchedName(start, s.absolute(start), place), place, call)
			if hold.Asks() {
				return hold
			}
			whole = whole && seen
		}
		if !whole {
			if hold := s.hold(HoldDeleteUnchecked, Tilde(start, s.Places.Home)); hold.Asks() {
				return hold
			}
		}
	}
	return Hold{}
}

func (s Spot) builtUnder(f findCommand, start, place string, call Call) (hold Hold, whole bool) {
	itself, each := f.judged(s.Effort, start, s.IsFolder != nil && s.IsFolder(s.deleted(place, start)))
	judged := map[string]bool{}
	built := func(found string, walks ...findWalk) Hold {
		for _, w := range walks {
			for _, r := range w.reached {
				if hold := s.builtHold(r, found, call, judged); hold.Asks() {
					return hold
				}
			}
		}
		return Hold{}
	}
	if startIsFound(f.expr) {
		if hold := built(path.Clean(start), itself); hold.Asks() {
			return hold, true
		}
	}
	whole = s.WalkFolder(s.deleted(place, start), s.Effort, func(rel string, entry fs.DirEntry, _ func() IgnoreFinding) error {
		if !s.Effort.Spend(1) {
			return fs.SkipAll
		}
		if entry.IsDir() && SameName(entry.Name(), ".git") {
			return fs.SkipDir
		}
		walks, pruned := each(rel, entry)
		if hold = built(path.Join(start, rel), walks...); hold.Asks() {
			return fs.SkipAll
		}
		if entry.IsDir() && pruned {
			return fs.SkipDir
		}
		return nil
	})
	if !hold.Asks() {
		hold = s.ExhaustedHold()
	}
	return hold, whole
}

func (s Spot) builtHold(r removal, found string, call Call, judged map[string]bool) Hold {
	for _, target := range r.targets {
		if target == foundPath || !strings.Contains(target, foundPath) {
			continue
		}
		if !s.Effort.Spend(builtSteps(target, found)) {
			return s.ExhaustedHold()
		}
		written := cleanedPath(strings.ReplaceAll(target, foundPath, found))
		folder, hold := path.Dir(written), Hold{}
		alike := !entersFolder(written) && !strings.ContainsAny(written, GlobChars) && !SameName(path.Base(written), ".git") && !s.ownPlaces().touchOwn(s.absolute(written))
		if !alike || !judged[folder] {
			hold = s.deletes([]string{written}, call, nil)
			judged[folder] = judged[folder] || alike
		}
		if !hold.Asks() && !r.moves {
			hold = s.removedHold([]string{written}, r.folders, call)
		}
		if hold.Asks() {
			return hold
		}
	}
	return Hold{}
}

func builtSteps(target, found string) int {
	return matchSteps + (len(target)+strings.Count(target, foundPath)*len(found))/builtPerStep
}

func cleanedPath(written string) string {
	clean := path.Clean(written)
	if strings.HasSuffix(written, "/") && clean != "/" {
		clean += "/"
	}
	return clean
}

func (s Spot) gitIsFolder(start string) bool {
	if s.IsFolder == nil {
		return false
	}
	return s.IsFolder(path.Join(s.absolute(start), ".git"))
}

type removal struct {
	targets []string
	folders bool
	moves   bool
}

func (r removal) takesFound() bool {
	return len(r.targets) == 0 || slices.Contains(r.targets, foundPath)
}

func (r removal) buildsPaths() bool {
	return slices.ContainsFunc(r.targets, func(target string) bool { return target != foundPath && strings.Contains(target, foundPath) })
}

func (r removal) namesFound() bool {
	return slices.ContainsFunc(r.targets, func(target string) bool { return strings.Contains(target, foundPath) })
}

func (s Spot) startedBy(f findCommand) map[int]Reached {
	expr := f.expr
	started := map[int]Reached{}
	for i := 0; i < len(expr); i = testEnd(expr, i) {
		if slices.Contains(findRunsCommand, expr[i]) {
			started[i] = Reach(s.Effort, Call{Context: f.context, Words: expr[i+1 : execEnd(expr, i+1)]})
		}
	}
	return started
}

func (s Spot) removalsRun(started map[int]Reached) map[int][]removal {
	runs := map[int][]removal{}
	for i, reached := range started {
		runs[i] = s.removedBy(reached)
	}
	return runs
}

func testEnd(expr []string, i int) int {
	word := Written(expr[i])
	switch {
	case slices.Contains(findRunsCommand, word):
		return execEnd(expr, i+1) + 1
	case word == "-fprintf":
		return i + 3
	case slices.Contains(findNameTests, word), slices.Contains(findSettings, word), slices.Contains(findValueTests, word), strings.HasPrefix(word, "-newer"):
		return i + 2
	}
	return i + 1
}

func (f findCommand) removals() []removal {
	var out []removal
	for i := 0; i < len(f.expr); i = testEnd(f.expr, i) {
		if f.expr[i] == findDeletes {
			out = append(out, removal{})
		}
		out = append(out, f.runs[i]...)
	}
	return out
}

func (f findCommand) deletesItself() bool {
	for i := 0; i < len(f.expr); i = testEnd(f.expr, i) {
		if f.expr[i] == findDeletes {
			return true
		}
	}
	return false
}

func execEnd(words []string, start int) int {
	end := start
	for end < len(words) && !execCloses(words, start, end) {
		end++
	}
	return end
}

func (s Spot) removedBy(reached Reached) []removal {
	out := s.removals(reached.Commands)
	for _, script := range reached.Scripts {
		if strings.Contains(script.Text, foundPath) {
			out = append(out, s.removedIn(script)...)
		}
	}
	return out
}

func (s Spot) removedIn(script Script) []removal {
	inner, known := s.scripts[script.Text]
	if !known {
		return []removal{{targets: []string{UnreadWord(script.Text)}}}
	}
	var out []removal
	inner.Any(func(step Step) bool {
		for _, r := range s.removals(step.Commands) {
			if r.namesFound() {
				out = append(out, r)
			}
		}
		return s.Effort.Spent()
	})
	return out
}

func (s Spot) removals(commands []Call) []removal {
	var out []removal
	for _, command := range commands {
		if !s.Effort.Spend(len(command.Words)) {
			break
		}
		name, args := ProgramKey(command.Words[0]), command.Words[1:]
		if deletesOnly(name, args) {
			out = append(out, removal{targets: operands(args), folders: removesFolders(name, args)})
			continue
		}
		if name == "find" {
			if inner := readFind(args); inner.deletesItself() {
				out = append(out, removal{targets: inner.entered(), folders: true})
			}
		}
		if targets := s.deletedBy(name, args, command).files; len(targets) > 0 {
			out = append(out, removal{targets: targets, folders: true, moves: name == "mv"})
		}
	}
	return out
}

func (f findCommand) sparesGit(effort *Effort, start string, gitIsFolder bool) bool {
	p := gitProbe{find: f, effort: effort, names: map[string]bool{}, start: start}
	if path.Clean(start) != "." && startIsFound(f.expr) && p.walk(start, start, true, true).deletes {
		return false
	}
	return p.spares(".git", gitIsFolder)
}

type gitProbe struct {
	find   findCommand
	effort *Effort
	names  map[string]bool
	start  string
}

func (p gitProbe) walk(top, at string, isStart, isFolder bool) findWalk {
	w := findWalk{names: p.names, effort: p.effort, runs: p.find.runs, words: p.find.expr, start: top, at: at, isStart: isStart, isFolder: isFolder}
	w.either(surely)
	if w.next < len(w.words) {
		w.deletes = true
	}
	return w
}

func (p gitProbe) spares(git string, isFolder bool) bool {
	itself := p.walk(p.start, p.start, true, true)
	for _, base := range basesOf(p.start) {
		folder := base + git
		top := folder[:strings.LastIndexByte(folder, '/')]
		for _, probe := range gitProbes {
			if itself.tooDeep(1 + strings.Count(git+probe, "/")) {
				continue
			}
			w := p.walk(top, folder+probe, false, probe == "" && isFolder)
			if w.deletes {
				return false
			}
			if probe == "" && w.pruned && !p.find.depthFirst {
				break
			}
		}
	}
	return true
}

func basesOf(start string) []string {
	return slices.Compact([]string{strings.TrimRight(start, "/") + "/", start + "/"})
}

func (f findCommand) judged(effort *Effort, start string, isFolder bool) (itself findWalk, each func(rel string, entry fs.DirEntry) (walks []findWalk, pruned bool)) {
	bases := basesOf(start)
	walk := func(at string, entry fs.DirEntry) findWalk {
		w := findWalk{effort: effort, runs: f.runs, words: f.expr, start: start, at: at, isStart: entry == nil, isFolder: entry == nil && isFolder || entry != nil && entry.IsDir(), entry: entry}
		w.either(surely)
		if w.next < len(w.words) {
			w.deletes, w.reached = true, f.removals()
		}
		return w
	}
	itself = walk(start, nil)
	return itself, func(rel string, entry fs.DirEntry) (walks []findWalk, pruned bool) {
		below := 1 + strings.Count(rel, "/")
		if itself.tooDeep(below) {
			return nil, true
		}
		pruned = true
		for _, base := range bases {
			w := walk(base+rel, entry)
			pruned = pruned && (w.pruned && !f.depthFirst || itself.tooDeep(below+1))
			walks = append(walks, w)
		}
		return walks, pruned
	}
}

func (f findCommand) deletesUnder(effort *Effort, start string) deletesInside {
	itself, each := f.judged(effort, start, true)
	if startIsFound(f.expr) && itself.deletesFolder {
		return deletesAll
	}
	inside := ""
	repositories := gitProbe{find: f, effort: effort, names: map[string]bool{}, start: start}
	return func(rel string, entry fs.DirEntry) (deleted, pruned bool) {
		if inside != "" && strings.HasPrefix(rel, inside) {
			return true, false
		}
		if SameName(entry.Name(), ".git") {
			return !repositories.spares(rel, entry.IsDir()), false
		}
		walks, pruned := each(rel, entry)
		for _, w := range walks {
			deleted = deleted || w.deletes
			if w.deletesFolder {
				inside, pruned = rel+"/", false
			}
		}
		return deleted, pruned
	}
}

func startIsFound(expr []string) bool {
	at := slices.Index(expr, "-mindepth")
	return at < 0 || at+1 == len(expr) || expr[at+1] == "0"
}

type findWalk struct {
	names    map[string]bool
	effort   *Effort
	runs     map[int][]removal
	words    []string
	next     int
	unpaid   int
	start    string
	at       string
	isStart  bool
	isFolder bool
	entry    fs.DirEntry
	deletes  bool
	pruned   bool
	levels   int

	deletesFolder bool
	reached       []removal
}

func (w *findWalk) spend(size int) bool {
	steps := w.unpaid / findPerStep
	w.unpaid += 1 + size - steps*findPerStep
	return w.effort.Spend(steps)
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
	for w.next < len(w.words) && w.spend(len(w.words[w.next])) {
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
	if w.next >= len(w.words) {
		return maybe
	}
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
		if kinds := w.value(); w.isFolder && !Unread(kinds) && !strings.Contains(kinds, "d") {
			return never
		}
		return w.kind(w.words[w.next-1])
	case "-empty":
		return w.empty()
	case "-false":
		return never
	case "-true", "-print", "-print0", "-ls", "-depth", "-d", "-xdev", "-x", "-mount", "-noleaf", "-follow", "-daystart":
		return surely
	case "-prune":
		w.pruned = w.pruned || reach == surely
		return surely
	case findDeletes:
		w.deletes = w.deletes || reach != never && (w.isStart || !w.isFolder)
		return maybe
	case "-regex":
		return w.endsIn(w.value())
	}
	at := w.next - 1
	if word == "-size" && w.entry != nil && slices.Contains(noSize, wordAt(w.words, at+1)) {
		w.next++
		return w.empty()
	}
	w.next = testEnd(w.words, at)
	switch {
	case word == findDepth:
		if depth, err := strconv.Atoi(wordAt(w.words, at+1)); err == nil {
			w.levels = max(w.levels, 1+depth)
		}
		return surely
	case slices.Contains(findSettings, word):
		return surely
	}
	if reach == never {
		return maybe
	}
	for _, r := range w.runs[at] {
		w.reached = append(w.reached, r)
		if r.takesFound() && !r.moves {
			w.deletesFolder = w.deletesFolder || w.isFolder && r.folders
		}
		if w.entry == nil || r.takesFound() && !r.moves {
			w.deletes = w.deletes || w.isStart || !w.isFolder || r.folders
		}
	}
	return maybe
}

func (w *findWalk) endsIn(pattern string) verdict {
	ending, ok := strings.CutPrefix(pattern, `.*\.`)
	if ok && plainEnding(ending) {
		return w.matches("-name", "*."+ending)
	}
	ending = strings.ReplaceAll(strings.TrimSuffix(ending, "$"), `\`, "")
	inside, grouped := strings.CutPrefix(ending, "(")
	inside, closed := strings.CutSuffix(inside, ")")
	if !ok || !grouped || !closed {
		return maybe
	}
	value := never
	for choice := range strings.SplitSeq(inside, "|") {
		if !plainEnding(choice) {
			return maybe
		}
		value = max(value, min(maybe, w.matches("-name", "*."+choice)))
	}
	return value
}

func (w *findWalk) value() string {
	if w.next >= len(w.words) {
		return UnreadWord("")
	}
	w.next++
	return w.words[w.next-1]
}

func (w *findWalk) kind(kinds string) verdict {
	if w.entry == nil || Unread(kinds) {
		return maybe
	}
	var letter string
	switch w.entry.Type() {
	case 0:
		letter = "f"
	case fs.ModeDir:
		letter = "d"
	case fs.ModeSymlink:
		letter = "l"
	default:
		return maybe
	}
	if strings.Contains(kinds, letter) {
		return surely
	}
	return never
}

func (w *findWalk) empty() verdict {
	if w.entry == nil || w.isFolder {
		return maybe
	}
	info, err := w.entry.Info()
	switch {
	case err != nil:
		return maybe
	case info.Mode().IsRegular() && info.Size() == 0:
		return surely
	}
	return never
}

func namedExactly(pattern, subject string) verdict {
	if strings.Contains(pattern, `\`) || strings.Contains(pattern, "[[") {
		return maybe
	}
	flat := func(s string) string { return strings.ReplaceAll(s, "/", "\x00") }
	matched, err := path.Match(flat(strings.ReplaceAll(pattern, "[!", "[^")), flat(subject))
	switch {
	case err != nil:
		return maybe
	case matched:
		return surely
	}
	return never
}

func (w *findWalk) matches(test, pattern string) verdict {
	if Unread(pattern) || !w.effort.Spend(len(pattern)/pathBytesPerStep) {
		return maybe
	}
	subject := w.at
	byName := test == "-name" || test == "-iname"
	if byName {
		subject = path.Base(w.at)
	}
	if w.entry != nil {
		if strings.HasPrefix(test, "-i") {
			return namedExactly(strings.ToLower(pattern), strings.ToLower(subject))
		}
		return namedExactly(pattern, subject)
	}
	folded := globMatches(FoldName(pattern), FoldName(subject))
	switch {
	case globMatches(pattern, subject) || folded && strings.HasPrefix(test, "-i"):
		return certainty(!strings.ContainsAny(pattern, `[\`))
	case folded:
		return maybe
	case strings.Contains(pattern, `\`):
		return maybe
	case w.isStart, w.tooDeep(2), byName && !w.nameInGit(pattern), !byName && !pathInGit(pattern, w.start):
		return never
	}
	return maybe
}

func (w *findWalk) tooDeep(below int) bool {
	return w.levels > 0 && below >= w.levels
}

func (w *findWalk) nameInGit(pattern string) bool {
	inside, known := w.names[pattern]
	if !known {
		inside = !w.effort.Spend(len(foldedGitNames)*(1+len(pattern)/pathBytesPerStep)) || nameInGit(pattern)
		w.names[pattern] = inside
	}
	return inside
}

func gitFoldersFrom(start string) []string {
	return slices.Compact([]string{strings.TrimRight(start, "/") + "/.git", start + "/.git"})
}

func globMatches(pattern, text string) bool {
	if !strings.ContainsAny(pattern, GlobChars+`\\`) {
		return pattern == text
	}
	flat := func(s string) string { return strings.ReplaceAll(s, "/", "\x00") }
	ok, err := path.Match(flat(widened(pattern)), flat(text))
	return ok || err != nil
}

func widened(pattern string) string {
	return replaceClasses(pattern, func(string) string { return "?" })
}

func replaceClasses(pattern string, with func(class string) string) string {
	if !strings.Contains(pattern, "[") {
		return pattern
	}
	var b strings.Builder
	read := globReading{}.over([]rune(pattern))
	for at := 0; at < len(read.text); {
		if read.text[at] == '[' {
			if class := read.class(at); class.width > 0 {
				b.WriteString(with(string(read.text[at+1 : at+class.width-1])))
				at += class.width
				continue
			}
		}
		b.WriteRune(read.text[at])
		at++
	}
	return b.String()
}

func foldNames(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = FoldName(name)
	}
	return out
}

func nameInGit(pattern string) bool {
	folded := FoldName(pattern)
	pattern = widened(folded)
	if slices.ContainsFunc(foldedGitNames, func(name string) bool { return globMatches(pattern, name) }) {
		return true
	}
	if strings.HasPrefix(folded, coreDumps) {
		return false
	}
	wild := strings.ContainsAny(pattern, GlobChars)
	if strings.Trim(pattern, "0123456789abcdef"+GlobChars) == "" {
		return wild || len(pattern) == 2 || len(pattern) >= 38
	}
	return wild && !strings.HasPrefix(pattern, ".") && !strings.Contains(pattern, "~") && !namesExtension(folded)
}

func namesExtension(pattern string) bool {
	parts := strings.Split(replaceClasses(pattern, func(class string) string {
		if plainEnding(class) {
			return class[:1]
		}
		return "?"
	}), ".")
	return slices.ContainsFunc(parts[1:], func(part string) bool {
		return !strings.ContainsAny(part, "*[") && strings.Trim(part, "0123456789?") != ""
	})
}

func plainEnding(text string) bool {
	return text != "" && !strings.ContainsFunc(text, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	})
}

func pathInGit(pattern, start string) bool {
	pattern = widened(FoldName(pattern))
	literal := len(pattern)
	if at := strings.IndexAny(pattern, GlobChars); at >= 0 {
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
		if (i == len(folders)-1 || !strings.ContainsAny(folder, GlobChars)) && !nameInGit(folder) {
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
