package read

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	searchName          = "search"
	searchRefusedPrefix = "search refused: "
	searchFailedPrefix  = "search failed: "
	maxResults          = 200
	maxSearchedBytes    = 1 << 20
	maxWalked           = 50_000
	maxShownRunes       = 300
	shownBeforeMatch    = 100
	shownCutMarker      = "… [line cut at 300 characters]"
	searchSchema        = `{"type":"object","properties":{"pattern":{"type":"string"},"name":{"type":"string"},"path":{"type":"string"}},"additionalProperties":false}`
	searchDescription   = "Searches the files under a folder, without running a command: use it instead of grep, rg or find. " +
		"`pattern` is a regular expression (Go's RE2 syntax; start it with (?i) to ignore case) matched against each line of each text file, " +
		"and the result gives each matching line as path:line number: text, cut to 300 characters around the first match. " +
		"`name` is a file name pattern such as *.go, matched against the file's name only; with `name` alone the result lists the files, " +
		"and with both, only files with that name are searched for the pattern. Give `pattern`, `name` or both. " +
		"`path` is the folder or file to search, relative to the session root or absolute; it defaults to the session root. " +
		"Paths in the result are relative to the session root. At most 200 results come back, with the total. " +
		"Folders named .git and links are skipped, and the pattern isn't searched for in binary files, files over 1 MiB, " +
		"or files with a secret-looking name such as .env; the result says how many it skipped. " +
		"Searching inside the project runs without asking; a path outside the project asks first, " +
		"and Zest's own config and state folders are never searched."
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
	return searchName
}

func (s *Search) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		Name:        searchName,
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
	read := permission.FileRead{Path: filepath.Clean(folder)}
	realRoot, err := filepath.EvalSymlinks(cfg.SessionRoot)
	if err != nil {
		return domain.PreparedCall{}, s.refused(fmt.Sprintf("the session root %s can't be resolved: %v", cfg.SessionRoot, err))
	}
	read.Shown = shownPath(cfg.SessionRoot, realRoot, read.Path)
	real, exists, err := resolve(read.Path)
	if err != nil {
		return domain.PreparedCall{}, s.refused(fmt.Sprintf("%s can't be reached: %v", read.Shown, unwrapPath(err)))
	}
	if s.read.guarded(read.Path, real) {
		return domain.PreparedCall{}, s.refused(read.Shown + " is in Zest's own config and state folders, which hold its API key, its config and your sessions, so the search tool never searches it")
	}
	if !exists {
		return domain.PreparedCall{}, s.refused(read.Shown + " does not exist")
	}
	read.Real, read.Linked = real, linked(cfg.SessionRoot, realRoot, read.Path, real)
	_, inside := within(realRoot, real)
	if !inside && cfg.InsideOnly != "" {
		return domain.PreparedCall{}, s.refused(read.Shown + " is outside the project, and " + cfg.InsideOnly)
	}
	read.Location = permission.ReadLocation(inside, read.Path, read.Real)
	info, err := os.Lstat(real)
	if err != nil {
		return domain.PreparedCall{}, s.refused(fmt.Sprintf("%s can't be checked: %v", read.Shown, unwrapPath(err)))
	}
	if problem := kindProblem(info.Mode()); problem != "" {
		return domain.PreparedCall{}, s.refused(read.Shown + problem)
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   searchName,
		Action: permission.Action{Kind: permission.ActionSearch, Tool: searchName, Read: read, Search: query},
	}, nil
}

func decodeSearch(raw []byte) (permission.SearchQuery, string, error) {
	invalid := func(text string) error { return errors.New("search input is not valid: " + text) }
	if len(raw) > maxInputBytes {
		return permission.SearchQuery{}, "", fmt.Errorf("search input is %d bytes, over the %d-byte limit", len(raw), maxInputBytes)
	}
	var in searchInput
	if err := json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)); err != nil {
		return permission.SearchQuery{}, "", fmt.Errorf("search input is not valid: %w", err)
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
		return q, "", invalid(`give "pattern", "name" or both`)
	case strings.ContainsRune(q.Pattern+q.Name+folder, 0):
		return q, "", invalid("it contains a NUL character")
	case strings.TrimSpace(folder) == "":
		return q, "", invalid(`"path" is empty`)
	case strings.Contains(q.Name, "/"):
		return q, "", invalid(`"name" matches file names, not paths, so it can't hold a /; put the folder in "path"`)
	}
	if q.Pattern != "" {
		if _, err := regexp.Compile(q.Pattern); err != nil {
			return q, "", invalid(fmt.Sprintf(`"pattern" is not a valid regular expression: %v`, err))
		}
	}
	if q.Name != "" {
		if _, err := path.Match(q.Name, ""); err != nil {
			return q, "", invalid(`"name" is not a valid file name pattern`)
		}
	}
	return q, folder, nil
}

type searchRun struct {
	query   permission.SearchQuery
	re      *regexp.Regexp
	fsys    fs.FS
	root    *os.Root
	show    func(string) string
	guarded func(string) bool
	shown   []string
	bytes   int
	results int
	files   int
	walked  int
	binary  int
	large   int
	secret  int
	failed  int
	start   string
	full    bool
	stopped bool
}

func (s *Search) Execute(ctx context.Context, call domain.PreparedCall, _ domain.ExecHooks) (domain.Outcome, error) {
	a := call.Action
	if a.Kind != permission.ActionSearch || a.Tool != searchName {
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
	run := &searchRun{query: a.Search, fsys: root.FS(), root: root, show: show, start: start}
	run.guarded = func(rel string) bool { return s.read.guarded(filepath.Join(base, filepath.FromSlash(rel))) }
	if a.Search.Pattern != "" {
		re, err := regexp.Compile(a.Search.Pattern)
		if err != nil {
			return s.failure(fmt.Sprintf("the pattern is not a valid regular expression: %v; %s", err, closeRoot(root))), nil
		}
		run.re = re
	}
	walkErr := fs.WalkDir(run.fsys, start, func(p string, d fs.DirEntry, err error) error {
		return run.visit(ctx, p, d, err)
	})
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
	return domain.Outcome{
		Status:    domain.StatusCompleted,
		Content:   s.read.cfg.Sanitizer.Sanitize(content),
		Truncated: run.results > len(run.shown),
		Summary:   s.read.cfg.Sanitizer.Sanitize(summary),
	}, nil
}

func (s *Search) walkBase(read permission.FileRead) (string, string, func(string) string, string) {
	cfg := s.read.cfg
	if read.Location != permission.LocationOutside {
		realRoot, err := filepath.EvalSymlinks(cfg.SessionRoot)
		if err != nil {
			return "", "", nil, fmt.Sprintf("the session root %s can't be resolved: %v", cfg.SessionRoot, err)
		}
		rel, inside := within(realRoot, read.Real)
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

var errWalkStopped = errors.New("search stopped")

func (r *searchRun) visit(ctx context.Context, p string, d fs.DirEntry, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if d != nil && d.IsDir() && p != r.start {
			r.failed++
			return fs.SkipDir
		}
		return err
	}
	r.walked++
	if r.walked > maxWalked {
		r.stopped = true
		return errWalkStopped
	}
	if d.IsDir() {
		if d.Name() == ".git" || r.guarded(p) {
			return fs.SkipDir
		}
		return nil
	}
	if !d.Type().IsRegular() || d.Name() == ".git" || r.guarded(p) {
		return nil
	}
	if r.query.Name != "" {
		matched, err := path.Match(r.query.Name, d.Name())
		if err != nil {
			return fmt.Errorf("the name pattern %q can't be used: %w", r.query.Name, err)
		}
		if !matched {
			return nil
		}
	}
	if r.re == nil {
		r.add(r.show(p))
		r.files++
		return nil
	}
	if permission.SecretName(p) {
		r.secret++
		return nil
	}
	return r.grep(ctx, p)
}

func (r *searchRun) grep(ctx context.Context, p string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	data, skip := r.load(p)
	switch skip {
	case skippedFailed:
		r.failed++
		return nil
	case skippedLarge:
		r.large++
		return nil
	}
	if bytes.IndexByte(data[:min(len(data), sniffBytes)], 0) >= 0 {
		r.binary++
		return nil
	}
	found := false
	for line := 1; len(data) > 0; line++ {
		text, rest, _ := bytes.Cut(data, []byte{'\n'})
		data = rest
		text = bytes.TrimSuffix(text, []byte{'\r'})
		loc := r.re.FindIndex(text)
		if loc == nil {
			continue
		}
		found = true
		r.add(fmt.Sprintf("%s:%d: %s", r.show(p), line, excerpt(text, loc[0], loc[1])))
	}
	if found {
		r.files++
	}
	return nil
}

type skipKind int

const (
	notSkipped skipKind = iota
	skippedLarge
	skippedFailed
)

func (r *searchRun) load(p string) ([]byte, skipKind) {
	f, err := r.root.OpenFile(filepath.FromSlash(p), openFlags, 0)
	if err != nil {
		return nil, skippedFailed
	}
	data, skip := readSearched(f)
	if err := f.Close(); err != nil {
		return nil, skippedFailed
	}
	return data, skip
}

func readSearched(f *os.File) ([]byte, skipKind) {
	info, err := f.Stat()
	switch {
	case err != nil || !info.Mode().IsRegular():
		return nil, skippedFailed
	case info.Size() > maxSearchedBytes:
		return nil, skippedLarge
	}
	var buf bytes.Buffer
	buf.Grow(int(info.Size()) + 1)
	if _, err := buf.ReadFrom(io.LimitReader(f, maxSearchedBytes+1)); err != nil {
		return nil, skippedFailed
	}
	if buf.Len() > maxSearchedBytes {
		return nil, skippedLarge
	}
	return buf.Bytes(), notSkipped
}

func excerpt(text []byte, start, end int) string {
	if utf8.RuneCount(text) <= maxShownRunes {
		return string(text)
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
	return shown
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

func (r *searchRun) add(line string) {
	r.results++
	if r.full || len(r.shown) == maxResults || r.bytes+len(line)+1 > maxTextBytes {
		r.full = true
		return
	}
	r.shown = append(r.shown, line)
	r.bytes += len(line) + 1
}

func (r *searchRun) describe() (string, string) {
	var summary, footer string
	switch {
	case r.results == 0:
		summary = "no matches"
		footer = summary
	case r.re == nil && len(r.shown) == r.results:
		summary = count(r.results, "file", "files")
		footer = summary
	case r.re == nil:
		summary = fmt.Sprintf("the first %d of %d files", len(r.shown), r.results)
		footer = summary + "; narrow the name or the path to see the rest"
	case len(r.shown) == r.results:
		summary = count(r.results, "match", "matches") + " in " + count(r.files, "file", "files")
		footer = summary
	default:
		summary = fmt.Sprintf("the first %d of %d matches, in %s", len(r.shown), r.results, count(r.files, "file", "files"))
		footer = summary + "; narrow the pattern or the path to see the rest"
	}
	if skipped := r.skipped(); skipped != "" {
		footer += ". Not searched: " + skipped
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

func (r *searchRun) skipped() string {
	var parts []string
	if r.binary > 0 {
		parts = append(parts, count(r.binary, "binary file", "binary files"))
	}
	if r.large > 0 {
		parts = append(parts, count(r.large, "file", "files")+" over 1 MiB")
	}
	if r.failed > 0 {
		parts = append(parts, count(r.failed, "file or folder", "files or folders")+" that couldn't be read")
	}
	if r.secret > 0 {
		parts = append(parts, count(r.secret, "file", "files")+" with a secret-looking name, which read asks for")
	}
	return strings.Join(parts, ", ")
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func closeRoot(root *os.Root) string {
	if err := root.Close(); err != nil {
		return fmt.Sprintf("closing the folder failed too: %v", err)
	}
	return "nothing was searched"
}

func (s *Search) refused(text string) error {
	return &domain.RejectedError{Text: s.read.cfg.Sanitizer.Sanitize(searchRefusedPrefix + text)}
}

func (s *Search) failure(text string) domain.Outcome {
	return domain.Outcome{Status: domain.StatusFailed, Content: s.read.cfg.Sanitizer.Sanitize(searchFailedPrefix + text), IsError: true}
}
