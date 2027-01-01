package read

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	SearchName          = "search"
	searchRefusedPrefix = "search refused: "
	searchFailedPrefix  = "search failed: "
	maxResults          = 200
	maxSearchedBytes    = 1 << 20
	maxWalked           = 500_000
	maxShownRunes       = 300
	shownBeforeMatch    = 100
	shownCutMarker      = "…"
	searchSchema        = `{"type":"object","properties":{"pattern":{"type":"string"},"name":{"type":"string"},"path":{"type":"string"}},"additionalProperties":false}`
)

var (
	shownCutNote      = fmt.Sprintf(". Lines starting or ending in %s were cut to %d characters", shownCutMarker, maxShownRunes)
	shortenedNote     = fmt.Sprintf(". Matches of more than %d lines were cut to their first %d", domain.SearchMatchLines, domain.SearchMatchLines)
	searchDescription = fmt.Sprintf("Searches the files under a folder, without running a command: use it instead of grep, rg or find. "+
		"`pattern` is a regular expression in Go's RE2 syntax, with no lookaround or backreferences (start it with (?i) to ignore case), "+
		"matched against each line of each text file, and across lines only if it must match \\n, as in @setup\\n\\s*def \\w+; the result gives each matching line as path:line number: text, cut to %d characters around the first match. "+
		"`name` matches the file's name only, such as *.go, with *, ? and [...]: no /, ** or {a,b}. With `name` alone the result lists the files, "+
		"and with both, only files with that name are searched for the pattern. Give `pattern`, `name` or both. "+
		"`path` is the folder or file to search, relative to the session root or absolute; it defaults to the session root. "+
		"Paths in the result are relative to the session root, or absolute outside it, in folder-name order. "+
		"At most %d results or %d KiB come back, with the total. Files and folders git ignores are skipped, such as node_modules; set `path` to one to search it. "+
		"Folders named .git and links are skipped, and the pattern isn't searched for in binary files, files over %d MiB, "+
		"or files with a secret-looking name such as .env; the result says how many it skipped. "+
		"Searching inside the project runs without asking.",
		maxShownRunes, maxResults, maxTextBytes>>10, maxSearchedBytes>>20)
)

type Search struct {
	read *Tool
}

var _ ports.Tool = (*Search)(nil)

type searchInput struct {
	Pattern *string `json:"pattern"`
	Name    *string `json:"name"`
	Path    *string `json:"path"`
}

func NewSearch(cfg Config) (*Search, error) {
	t, err := New(cfg)
	if err != nil {
		return nil, fmt.Errorf("search tool: %w", err)
	}
	return &Search{read: t}, nil
}

func (s *Search) Name() string {
	return SearchName
}

func (s *Search) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		ReadOnly:    true,
		Role:        conversation.RolePlanning,
		Name:        SearchName,
		Description: searchDescription,
		InputSchema: []byte(searchSchema),
	}
}

func (s *Search) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	query, folder, err := decodeSearch(raw)
	if err != nil {
		return domain.PreparedCall{}, err
	}
	cfg := s.read.cfg
	if !filepath.IsAbs(folder) {
		folder = filepath.Join(cfg.SessionRoot, folder)
	}
	read := permission.FileRead{Path: filepath.Clean(folder), Shown: filepath.Clean(folder)}
	realRoot, err := filepath.EvalSymlinks(cfg.SessionRoot)
	if err != nil {
		return domain.PreparedCall{}, s.refused(read, query, fmt.Sprintf("the session root %s can't be resolved: %v", cfg.SessionRoot, err))
	}
	read.Shown = shownPath(cfg.SessionRoot, realRoot, read.Path)
	real, exists, err := resolve(read.Path)
	if err != nil {
		return domain.PreparedCall{}, s.refused(read, query, fmt.Sprintf("%s can't be reached: %v", read.Shown, unwrapPath(err)))
	}
	old := s.read.oldChat(real)
	if !old && s.read.guarded(read.Path, real) {
		return domain.PreparedCall{}, s.refused(read, query, read.Shown+" is in Zest's own config and state folders, which hold its API key, its config and your sessions, so the search tool never searches it")
	}
	if ownProcess(read.Path, real) {
		return domain.PreparedCall{}, s.refused(read, query, read.Shown+ownProcessRefusal+", so the search tool never searches it")
	}
	if !exists {
		return domain.PreparedCall{}, s.refused(read, query, read.Shown+" does not exist")
	}
	read.Real, read.Linked = real, linked(cfg.SessionRoot, realRoot, read.Path, real)
	_, inside := contain.Rel(realRoot, real)
	if !inside && !old && cfg.InsideOnly != "" {
		return domain.PreparedCall{}, s.refused(read, query, read.Shown+" is outside the project, and "+cfg.InsideOnly)
	}
	info, err := os.Lstat(real)
	if err != nil {
		return domain.PreparedCall{}, s.refused(read, query, fmt.Sprintf("%s can't be checked: %v", read.Shown, unwrapPath(err)))
	}
	if problem := kindProblem(info.Mode()); problem != "" {
		return domain.PreparedCall{}, s.refused(read, query, read.Shown+problem)
	}
	read.Dir = info.IsDir()
	if inside && hardLinked(info) {
		if cfg.InsideOnly != "" {
			return domain.PreparedCall{}, s.refused(read, query, read.Shown+hardLinkedOutside+", and "+cfg.InsideOnly)
		}
		inside, read.HardLinked = false, true
	}
	read.Location = permission.ReadLocation(inside, read.Path, read.Real)
	if cfg.NeverAsks != "" && read.Location == permission.LocationProtected {
		return domain.PreparedCall{}, s.refused(read, query, read.Shown+" has a secret-looking name, and "+cfg.NeverAsks+", so it can't search it")
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   SearchName,
		Action: permission.Action{Kind: permission.ActionSearch, Tool: SearchName, Read: read, Search: query},
	}, nil
}

func decodeSearch(raw []byte) (permission.SearchQuery, string, error) {
	var in searchInput
	if err := toolinput.Decode(raw, maxInputBytes, &in); err != nil {
		return permission.SearchQuery{}, "", err
	}
	var q permission.SearchQuery
	folder := "."
	if in.Pattern != nil {
		q.Pattern = *in.Pattern
	}
	if in.Name != nil {
		q.Name = *in.Name
	}
	if in.Path != nil {
		folder = *in.Path
	}
	switch {
	case q.Pattern == "" && q.Name == "":
		return q, "", errors.New(`give "pattern", "name" or both`)
	case strings.ContainsRune(q.Pattern+q.Name+folder, 0):
		return q, "", errors.New("it contains a NUL character")
	case strings.TrimSpace(folder) == "":
		return q, "", errors.New(`"path" is empty`)
	case strings.Contains(q.Name, "/"):
		return q, "", errors.New(`"name" matches file names, not paths, so it can't hold a /; put the folder in "path"`)
	case strings.Contains(q.Name, "{") && strings.Contains(q.Name, ","):
		return q, "", errors.New(`"name" can't hold {a,b}: search once for each name`)
	}
	if err := toolinput.CheckPath(folder); err != nil {
		return q, "", err
	}
	if q.Pattern != "" {
		var run searchRun
		if err := run.setPattern(q.Pattern); err != nil {
			return q, "", fmt.Errorf(`"pattern" is not a valid regular expression: %w; RE2 has no lookaround or backreferences, and a literal ( [ . * + ? needs a \ before it`, err)
		}
		if run.needsCarriageReturn {
			return q, "", errors.New(`"pattern" needs \r\n, which never matches: search reads every line break as \n, also in a file that writes it as \r\n, so write \n`)
		}
	}
	if q.Name != "" {
		if _, err := path.Match(q.Name, ""); err != nil {
			return q, "", fmt.Errorf(`"name" is not a valid file name pattern (%w): it takes *, ? and [...], and a [ needs its ]`, err)
		}
	}
	return q, folder, nil
}

func (s *Search) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	a := call.Action
	if a.Kind != permission.ActionSearch || a.Tool != SearchName {
		return domain.Outcome{}, fmt.Errorf("search tool: call %s is not a search", call.CallID)
	}
	read := a.Read
	now, err := filepath.EvalSymlinks(read.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s.failure(read.Shown + " does not exist any more"), nil
	case err != nil:
		return s.failure(fmt.Sprintf("%s can't be reached: %v", read.Shown, unwrapPath(err))), nil
	case now != read.Real:
		return s.failure(read.Shown + " changed after it was checked: it now leads somewhere else"), nil
	}
	base, start, show, failure := s.walkBase(read)
	if failure != "" {
		return s.failure(failure), nil
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return s.failure(fmt.Sprintf("%s can't be opened: %v", read.Shown, unwrapPath(err))), nil
	}
	run := &searchRun{query: a.Search, root: root, show: show, base: base, userExcludes: s.read.cfg.UserExcludes, tracked: s.read.cfg.Tracked, start: start, inside: read.Location != permission.LocationOutside, keys: s.read.cfg.keys(), maxBytes: maxSearchedBytes}
	old := s.read.oldChat(read.Real)
	if old {
		run.everyFile, run.maxBytes = true, domain.OldChatCap
	}
	names := s.read.guardedNames()
	run.guarded = func(rel string) bool {
		p := filepath.Join(base, filepath.FromSlash(rel))
		return !s.read.oldChat(p) && heldByName(names, p) || ownProcess(p)
	}
	folders := append(s.read.guardedPlaces(), ownProcessFolders()...)
	run.guardedFolder = func(info fs.FileInfo) bool { return sameAsAny(info, folders) }
	if a.Search.Pattern != "" {
		if err := run.setPattern(a.Search.Pattern); err != nil {
			return s.failure(fmt.Sprintf("the pattern is not a valid regular expression: %v; %s", err, closeRoot(root))), nil
		}
	}
	walkErr := run.walk(ctx)
	if cerr := root.Close(); cerr != nil && walkErr == nil {
		walkErr = cerr
	}
	switch {
	case ctx.Err() != nil:
		return domain.Outcome{Status: domain.StatusCancelled, Content: "cancelled: the run was cancelled during the search", IsError: true}, nil
	case walkErr != nil && !errors.Is(walkErr, errWalkStopped):
		return s.failure(fmt.Sprintf("%s can't be searched: %v", read.Shown, unwrapPath(walkErr))), nil
	}
	content, summary := run.describe()
	out := domain.Outcome{
		Status:    domain.StatusCompleted,
		Content:   s.read.cfg.Sanitizer.Sanitize(content),
		Truncated: !run.complete(),
		Summary:   s.read.cfg.Sanitizer.Sanitize(summary),
	}
	if hooks.Capture > 0 {
		out.Raw = run.raw(read.Shown, content, s.read.cfg.Sanitizer.Sanitize)
	}
	if old {
		out = markedOld(out)
	}
	return out, nil
}

func (s *Search) walkBase(read permission.FileRead) (string, string, func(string) string, string) {
	cfg := s.read.cfg
	if read.Location != permission.LocationOutside {
		realRoot, err := filepath.EvalSymlinks(cfg.SessionRoot)
		if err != nil {
			return "", "", nil, fmt.Sprintf("the session root %s can't be resolved: %v", cfg.SessionRoot, err)
		}
		rel, inside := contain.Rel(realRoot, read.Real)
		if !inside {
			return "", "", nil, read.Shown + " changed after it was checked: it is no longer inside the project"
		}
		return realRoot, filepath.ToSlash(rel), func(p string) string { return p }, ""
	}
	info, err := os.Stat(read.Real)
	if err != nil {
		return "", "", nil, fmt.Sprintf("%s can't be checked: %v", read.Shown, unwrapPath(err))
	}
	base, start := read.Real, "."
	if !info.IsDir() {
		base, start = filepath.Dir(read.Real), filepath.Base(read.Real)
	}
	return base, start, func(p string) string { return filepath.Join(base, filepath.FromSlash(p)) }, ""
}

func excerpt(text []byte, start, end int) (string, bool) {
	if utf8.RuneCount(text) <= maxShownRunes {
		return string(text), false
	}
	from, prefix := 0, ""
	if utf8.RuneCount(text[:end]) > maxShownRunes {
		from = max(utf8.RuneCount(text[:start])-shownBeforeMatch, 0)
		prefix = "…"
	}
	first := runeOffset(text, from)
	last := first + runeOffset(text[first:], maxShownRunes)
	shown := prefix + string(text[first:last])
	if last < len(text) {
		shown += shownCutMarker
	}
	return shown, true
}

func runeOffset(text []byte, runes int) int {
	end := 0
	for range runes {
		if end >= len(text) {
			break
		}
		_, width := utf8.DecodeRune(text[end:])
		end += width
	}
	return end
}

func (r *searchRun) add(line shownLine) {
	r.results++
	if r.full.Load() || len(r.shown) == maxResults || r.bytes+len(line.text)+1 > maxTextBytes {
		r.full.Store(true)
		return
	}
	r.shown = append(r.shown, line.text)
	if line.line > 0 {
		r.matches = append(r.matches, domain.SearchMatch{Path: line.path, Line: line.line, Text: line.part})
	}
	if !slices.Contains(r.shownFiles, line.path) {
		r.shownFiles = append(r.shownFiles, line.path)
	}
	r.bytes += len(line.text) + 1
	r.cut = r.cut || line.cut
	r.shortened = r.shortened || line.shortened
}

func (r *searchRun) complete() bool {
	return r.results == len(r.shown) && !r.stopped && r.unfinished == 0 && !r.shortened
}

func (r *searchRun) describe() (string, string) {
	var summary, footer string
	switch {
	case r.results == 0:
		summary = "no matches"
		footer = summary
	case r.re == nil && len(r.shown) == r.results:
		summary = domain.CountOf(r.results, "file", "files")
		footer = summary
	case r.re == nil:
		summary = fmt.Sprintf("the first %d of %d files", len(r.shown), r.results)
		footer = summary + "; narrow the name or the path to see the rest"
	case len(r.shown) == r.results:
		summary = domain.CountOf(r.results, "match", "matches") + " in " + domain.CountOf(r.files, "file", "files")
		footer = summary
	default:
		summary = fmt.Sprintf("the first %d of %d matches, in %s", len(r.shown), r.results, domain.CountOf(r.files, "file", "files"))
		footer = summary + "; narrow the pattern or the path to see the rest"
	}
	if r.unfinished > 0 {
		summary += ", without the rest of " + domain.CountOf(r.unfinished, "file", "files")
	}
	if r.stopped {
		summary += fmt.Sprintf(", stopped after %d files and folders", maxWalked)
	}
	if skipped := r.skipped(); skipped != "" {
		footer += ". Not searched: " + skipped
	}
	if r.cut {
		footer += shownCutNote
	}
	if r.shortened {
		footer += shortenedNote
	}
	if r.stopped {
		footer += fmt.Sprintf(". It stopped after %d files and folders, so narrow the path", maxWalked)
	}
	footer = "[" + footer + "]"
	if len(r.shown) == 0 {
		return footer, summary
	}
	return strings.Join(r.shown, "\n") + "\n\n" + footer, summary
}

func (r *searchRun) raw(path, content string, sanitize func(string) string) *domain.RawResult {
	text := ""
	if len(r.shown) > 0 {
		text = strings.Join(r.shown, "\n") + "\n"
	}
	return &domain.RawResult{
		Source:         domain.SourceSearch,
		Trail:          sanitize("\n" + strings.TrimPrefix(content, text+"\n")),
		MaxOutputBytes: maxTextBytes,
		Search: &domain.RawSearch{
			Path: path, Pattern: r.query.Pattern, Name: r.query.Name,
			Matches: r.matches, Files: r.shownFiles, Complete: r.complete(),
			Text: domain.WholeStream(text),
		},
	}
}

func (r *searchRun) skipped() string {
	var parts []string
	if r.binary > 0 {
		parts = append(parts, domain.CountOf(r.binary, "binary file", "binary files"))
	}
	if r.large > 0 {
		parts = append(parts, fmt.Sprintf("%s over %d MiB", domain.CountOf(r.large, "file", "files"), r.maxBytes>>20))
	}
	if failed := r.failed + r.unread + int(r.closeFails.Load()); failed > 0 {
		parts = append(parts, domain.CountOf(failed, "file or folder", "files or folders")+" that couldn't be read")
	}
	if r.ignored > 0 {
		parts = append(parts, domain.CountOf(r.ignored, "file or folder", "files or folders")+" git ignores")
	}
	if r.secret > 0 {
		parts = append(parts, domain.CountOf(r.secret, "file", "files")+" with a secret-looking name, which read asks for")
	}
	if r.linked > 0 {
		parts = append(parts, domain.CountOf(r.linked, "file", "files")+" with more than one hard link, which read asks for, since "+pronoun(r.linked)+" may be a file outside the project under another name")
	}
	if r.unfinished > 0 {
		parts = append(parts, "the rest of "+domain.CountOf(r.unfinished, "file", "files")+", since this pattern reads it over and over, so use a simpler one")
	}
	return strings.Join(parts, ", ")
}

func pronoun(n int) string {
	if n == 1 {
		return "it"
	}
	return "each"
}

func closeRoot(root *os.Root) string {
	if err := root.Close(); err != nil {
		return fmt.Sprintf("closing the folder failed too: %v", err)
	}
	return "nothing was searched"
}

func (s *Search) refused(read permission.FileRead, query permission.SearchQuery, text string) error {
	return &domain.RejectedError{
		Text:   s.read.cfg.Sanitizer.Sanitize(searchRefusedPrefix + text),
		Reason: s.read.cfg.Sanitizer.Sanitize(text),
		Action: permission.Action{Kind: permission.ActionSearch, Tool: SearchName, Read: read, Search: query},
	}
}

func (s *Search) failure(text string) domain.Outcome {
	return domain.Outcome{Status: domain.StatusFailed, Content: s.read.cfg.Sanitizer.Sanitize(searchFailedPrefix + text), Summary: s.read.cfg.Sanitizer.Sanitize(text), IsError: true}
}
