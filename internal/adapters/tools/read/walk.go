package read

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	searchWindow         = 256
	searchQueuePerWorker = 4
)

var errWalkStopped = errors.New("search stopped")

type searchRun struct {
	query         permission.SearchQuery
	re            *regexp.Regexp
	whole         *regexp.Regexp
	across        *acrossLines
	prefilter     *prefilter
	root          *os.Root
	show          func(string) string
	guarded       func(string) bool
	guardedFolder func(fs.FileInfo) bool
	base          string
	userExcludes  string
	tracked       func(root string) ([]string, error)
	inIndex       map[string]bool
	start         string
	inside        bool
	everyFile     bool
	maxBytes      int64
	keys          hide.Keys
	found         func(string)
	shown         []string
	matches       []domain.SearchMatch
	shownFiles    []string
	bytes         int
	results       int
	files         int
	walked        int
	binary        int
	large         int
	secret        int
	linked        int
	failed        int
	unread        int
	unfinished    int

	needsCarriageReturn bool
	ignored             int
	stopped             bool
	cut                 bool
	shortened           bool
	full                atomic.Bool
	closeFails          atomic.Int64
	crash               atomic.Pointer[error]
	jobs                chan *fileHit
	pending             chan *fileHit
}

type folder struct {
	root  *os.Root
	owned bool
	refs  atomic.Int64
	run   *searchRun
}

func (r *searchRun) openFolder(root *os.Root, owned bool) *folder {
	f := &folder{root: root, owned: owned, run: r}
	f.refs.Store(1)
	return f
}

func (f *folder) hold() {
	f.refs.Add(1)
}

func (f *folder) release() {
	if f.refs.Add(-1) != 0 || !f.owned {
		return
	}
	if err := f.root.Close(); err != nil {
		f.run.closeFails.Add(1)
	}
}

type shownLine struct {
	text      string
	path      string
	line      int
	part      string
	cut       bool
	shortened bool
}

type fileHit struct {
	folder     *folder
	name       string
	path       string
	lines      []shownLine
	bytes      int
	matches    int
	unfinished bool
	skip       skipKind
	done       chan struct{}
}

type skipKind int

const (
	notSkipped skipKind = iota
	skippedLarge
	skippedBinary
	skippedFailed
	skippedLinked
)

func (r *searchRun) walk(ctx context.Context) error {
	if r.re == nil {
		return r.walkFrom(ctx)
	}
	workers := runtime.GOMAXPROCS(0)
	r.jobs = make(chan *fileHit, workers*searchQueuePerWorker)
	r.pending = make(chan *fileHit, searchWindow)
	var group sync.WaitGroup
	for range workers {
		group.Go(func() { r.work(ctx) })
	}
	merged := make(chan struct{})
	go func() {
		defer close(merged)
		r.mergeGuarded(ctx)
	}()
	err := r.walkFrom(ctx)
	close(r.jobs)
	close(r.pending)
	group.Wait()
	<-merged
	if crash := r.crash.Load(); crash != nil {
		return errors.Join(err, *crash)
	}
	return err
}

func (r *searchRun) walkFrom(ctx context.Context) error {
	info, err := r.root.Lstat(filepath.FromSlash(r.start))
	if err != nil {
		return err
	}
	r.walked++
	base := r.openFolder(r.root, false)
	defer base.release()
	if !info.IsDir() {
		return r.visitFile(ctx, base, filepath.FromSlash(r.start), r.start, fs.FileInfoToDirEntry(info))
	}
	if slices.ContainsFunc(strings.Split(r.start, "/"), func(part string) bool { return permission.SameName(part, ".git") }) || r.guarded(r.start) {
		return nil
	}
	if r.guardedFolder(info) {
		return nil
	}
	sub, err := r.root.OpenRoot(filepath.FromSlash(r.start))
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(sub.FS(), ".")
	if err != nil {
		return errors.Join(err, sub.Close())
	}
	return r.walkEntries(ctx, r.openFolder(sub, true), r.start, entries, r.startIgnores())
}

func (r *searchRun) startIgnores() *ignoreFrame {
	if r.everyFile {
		return nil
	}
	frame := r.addIgnore(r.excludes(), r.root, ".", ignoreFile)
	if r.start == "." {
		return frame
	}
	dir := "."
	for part := range strings.SplitSeq(r.start, "/") {
		dir = path.Join(dir, part)
		frame = r.addIgnore(frame, r.root, dir, path.Join(dir, ignoreFile))
	}
	return frame
}

func (r *searchRun) excludes() *ignoreFrame {
	rules, failed := rulesAt(r.userExcludes, r.base)
	r.failed += len(failed)
	var frame *ignoreFrame
	return frame.with(".", rules, false)
}

func (r *searchRun) isTracked(p string) bool {
	if r.inIndex == nil {
		r.inIndex = map[string]bool{}
		names, err := r.tracked(r.base)
		if err != nil {
			r.failed++
		}
		for _, name := range names {
			for ; name != "." && !r.inIndex[name]; name = path.Dir(name) {
				r.inIndex[name] = true
			}
		}
	}
	return r.inIndex[p]
}

func (r *searchRun) addIgnore(frame *ignoreFrame, root *os.Root, dir, name string) *ignoreFrame {
	data, failed := readIgnore(root, filepath.FromSlash(name))
	if failed {
		r.failed++
	}
	return frame.with(dir, data, false)
}

func (r *searchRun) walkFolder(ctx context.Context, parent *folder, name, rel string, ignores *ignoreFrame) error {
	sub, err := parent.root.OpenRoot(name)
	if err != nil {
		r.failed++
		return nil
	}
	if info, err := sub.Stat("."); err != nil || r.guardedFolder(info) {
		if err != nil {
			r.failed++
		}
		if cerr := sub.Close(); cerr != nil {
			r.closeFails.Add(1)
		}
		return nil
	}
	entries, err := fs.ReadDir(sub.FS(), ".")
	if err != nil {
		r.failed++
		if cerr := sub.Close(); cerr != nil {
			r.closeFails.Add(1)
		}
		return nil
	}
	return r.walkEntries(ctx, r.openFolder(sub, true), rel, entries, r.addIgnore(ignores, sub, rel, ignoreFile))
}

func (r *searchRun) walkEntries(ctx context.Context, dir *folder, rel string, entries []fs.DirEntry, ignores *ignoreFrame) error {
	defer dir.release()
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.walked++
		if r.walked > maxWalked {
			r.stopped = true
			return errWalkStopped
		}
		p := path.Join(rel, entry.Name())
		within := ignores
		if ignores.ignored(p, entry.IsDir()) {
			if !r.isTracked(p) {
				r.ignored++
				continue
			}
			within = everythingIgnored
		}
		if !entry.IsDir() {
			if err := r.visitFile(ctx, dir, entry.Name(), p, entry); err != nil {
				return err
			}
			continue
		}
		if permission.SameName(entry.Name(), ".git") || r.guarded(p) {
			continue
		}
		if err := r.walkFolder(ctx, dir, entry.Name(), p, within); err != nil {
			return err
		}
	}
	return nil
}

func (r *searchRun) visitFile(ctx context.Context, dir *folder, name, p string, entry fs.DirEntry) error {
	if !entry.Type().IsRegular() || permission.SameName(entry.Name(), ".git") || r.guarded(p) {
		return nil
	}
	if r.query.Name != "" {
		matched, err := path.Match(r.query.Name, entry.Name())
		if err != nil {
			return fmt.Errorf("the name pattern %q can't be used: %w", r.query.Name, err)
		}
		if !matched {
			return nil
		}
	}
	if r.found != nil {
		if permission.SecretToRead(p) {
			return nil
		}
		if r.files == MaxProjectFiles {
			return errWalkStopped
		}
		r.found(p)
		r.files++
		return nil
	}
	if r.re == nil {
		shown := r.show(p)
		r.add(shownLine{text: shown, path: shown})
		r.files++
		return nil
	}
	if (permission.SecretToRead(p) || permission.SecretToRead(filepath.Join(r.base, filepath.FromSlash(p)))) && p != r.start {
		r.secret++
		return nil
	}
	return r.queue(ctx, &fileHit{folder: dir, name: name, path: p, done: make(chan struct{})})
}

func (r *searchRun) queue(ctx context.Context, hit *fileHit) error {
	select {
	case r.pending <- hit:
	case <-ctx.Done():
		return ctx.Err()
	}
	hit.folder.hold()
	select {
	case r.jobs <- hit:
		return nil
	case <-ctx.Done():
		hit.folder.release()
		return ctx.Err()
	}
}

func (r *searchRun) work(ctx context.Context) {
	for hit := range r.jobs {
		if ctx.Err() == nil {
			r.grepGuarded(ctx.Done(), hit)
		}
		hit.folder.release()
		close(hit.done)
	}
}

func (r *searchRun) merge(ctx context.Context) {
	for hit := range r.pending {
		select {
		case <-hit.done:
		case <-ctx.Done():
			return
		}
		switch hit.skip {
		case skippedFailed:
			r.unread++
		case skippedLarge:
			r.large++
		case skippedBinary:
			r.binary++
		case skippedLinked:
			r.linked++
		}
		if hit.unfinished {
			r.unfinished++
		}
		if hit.matches == 0 {
			continue
		}
		r.files++
		for _, line := range hit.lines {
			r.add(line)
		}
		r.results += hit.matches - len(hit.lines)
	}
}

func (r *searchRun) mergeGuarded(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			crash := fmt.Errorf("collecting the search results crashed: %v", p)
			r.crash.CompareAndSwap(nil, &crash)
			for range r.pending {
			}
		}
	}()
	r.merge(ctx)
}

func (r *searchRun) grepGuarded(stop <-chan struct{}, hit *fileHit) {
	defer func() {
		if p := recover(); p != nil {
			hit.skip = skippedFailed
			crash := fmt.Errorf("searching %s crashed: %v", hit.path, p)
			r.crash.CompareAndSwap(nil, &crash)
		}
	}()
	r.grep(stop, hit)
}

func stopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

func (r *searchRun) grep(stop <-chan struct{}, hit *fileHit) {
	data, skip := load(hit.folder.root, hit.name, r.inside, r.maxBytes)
	if skip == notSkipped && bytes.IndexByte(data[:min(len(data), sniffBytes)], 0) >= 0 {
		skip = skippedBinary
	}
	if skip != notSkipped {
		hit.skip = skip
		return
	}
	data = bytes.TrimPrefix(data, []byte(execution.ByteOrderMark))
	data = r.keys.Bytes(data)
	if r.across != nil {
		r.grepAcross(stop, hit, data)
		return
	}
	if !r.prefilter.mayMatch(data) {
		return
	}
	shown := r.show(hit.path)
	if r.whole != nil && bytes.IndexByte(data, '\r') < 0 {
		r.grepWhole(stop, hit, shown, data)
		return
	}
	for line := 1; len(data) > 0 && !stopped(stop); line++ {
		text, rest, _ := bytes.Cut(data, []byte{'\n'})
		data = rest
		r.grepLine(hit, shown, line, bytes.TrimSuffix(text, []byte{'\r'}))
	}
}

func (r *searchRun) grepWhole(stop <-chan struct{}, hit *fileHit, shown string, data []byte) {
	line, pos := 1, 0
	for pos < len(data) && !stopped(stop) {
		loc := r.whole.FindIndex(data[pos:])
		if loc == nil {
			return
		}
		first := pos + bytes.LastIndexByte(data[pos:pos+loc[0]], '\n') + 1
		if first >= len(data) {
			return
		}
		line += bytes.Count(data[pos:first], []byte{'\n'})
		text, _, _ := bytes.Cut(data[first:], []byte{'\n'})
		r.grepLine(hit, shown, line, text)
		pos = first + len(text) + 1
		line++
	}
}

func (r *searchRun) grepLine(hit *fileHit, shown string, line int, text []byte) {
	loc := r.re.FindIndex(text)
	if loc == nil {
		return
	}
	hit.matches++
	if r.hasEnough(hit) {
		return
	}
	part, cut := excerpt(text, loc[0], loc[1])
	result := fmt.Sprintf("%s:%d: %s", shown, line, part)
	hit.keep(shownLine{text: result, path: shown, line: line, part: part, cut: cut})
}

func (r *searchRun) hasEnough(hit *fileHit) bool {
	return r.full.Load() || len(hit.lines) == maxResults || hit.bytes > maxTextBytes
}

func (h *fileHit) keep(line shownLine) {
	h.lines = append(h.lines, line)
	h.bytes += len(line.text) + 1
}

func (r *searchRun) setPattern(pattern string) error {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return err
	}
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return err
	}
	r.re, r.prefilter = re, newPrefilter(tree)
	if needsNewline(tree) {
		r.needsCarriageReturn = needsCarriageReturn(tree)
		r.across, err = newAcrossLines(pattern)
		return err
	}
	r.whole, err = wholeFilePattern(pattern)
	return err
}

func wholeFilePattern(pattern string) (*regexp.Regexp, error) {
	multiline := "(?m)" + pattern
	tree, err := syntax.Parse(multiline, syntax.Perl)
	if err != nil {
		return nil, err
	}
	if anchoredToText(tree) {
		return nil, nil
	}
	withinLine(tree)
	re, err := regexp.Compile(tree.String())
	if err != nil {
		return nil, err
	}
	if prefix, _ := re.LiteralPrefix(); prefix == "" {
		return nil, nil
	}
	return re, nil
}

func withinLine(tree *syntax.Regexp) {
	switch tree.Op {
	case syntax.OpAnyChar:
		tree.Op = syntax.OpAnyCharNotNL
	case syntax.OpCharClass:
		tree.Rune = withoutNewline(tree.Rune)
	}
	for _, sub := range tree.Sub {
		withinLine(sub)
	}
}

func withoutNewline(ranges []rune) []rune {
	kept := make([]rune, 0, len(ranges)+2)
	for i := 0; i+1 < len(ranges); i += 2 {
		lo, hi := ranges[i], ranges[i+1]
		if hi < '\n' || lo > '\n' {
			kept = append(kept, lo, hi)
			continue
		}
		if lo < '\n' {
			kept = append(kept, lo, '\n'-1)
		}
		if hi > '\n' {
			kept = append(kept, '\n'+1, hi)
		}
	}
	return kept
}

func anchoredToText(tree *syntax.Regexp) bool {
	return tree.Op == syntax.OpBeginText || tree.Op == syntax.OpEndText || slices.ContainsFunc(tree.Sub, anchoredToText)
}

func load(root *os.Root, name string, inside bool, maxBytes int64) ([]byte, skipKind) {
	f, err := root.OpenFile(name, openFlags, 0)
	if err != nil {
		return nil, skippedFailed
	}
	data, skip := readSearched(f, inside, maxBytes)
	if err := f.Close(); err != nil {
		return nil, skippedFailed
	}
	return data, skip
}

func readSearched(f *os.File, inside bool, maxBytes int64) ([]byte, skipKind) {
	info, err := f.Stat()
	switch {
	case err != nil || !info.Mode().IsRegular():
		return nil, skippedFailed
	case inside && hardLinked(info):
		return nil, skippedLinked
	case info.Size() > maxBytes:
		return nil, skippedLarge
	}
	var buf bytes.Buffer
	buf.Grow(int(info.Size()) + 1)
	if _, err := buf.ReadFrom(io.LimitReader(f, maxBytes+1)); err != nil {
		return nil, skippedFailed
	}
	if int64(buf.Len()) > maxBytes {
		return nil, skippedLarge
	}
	return buf.Bytes(), notSkipped
}
