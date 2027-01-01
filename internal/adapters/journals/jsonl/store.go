package jsonl

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructionsdomain "github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

const (
	journalSuffix = ".jsonl"
	lockSuffix    = ".lock"
	outputSuffix  = ".output"
)

type Store struct {
	dir       string
	real      string
	reviews   string
	originals string
	snapshots ports.SnapshotStore
}

var (
	_ ports.JournalStore = (*Store)(nil)
	_ ports.OutputStore  = (*Store)(nil)
	_ ports.ReviewStore  = (*Store)(nil)
)

func NewStore(dir, reviews, originals string, snapshots ports.SnapshotStore) (*Store, error) {
	if snapshots == nil {
		return nil, errors.New("the journal store needs a snapshot store to delete a session's snapshots")
	}
	if !filepath.IsAbs(dir) || !filepath.IsAbs(reviews) || !filepath.IsAbs(originals) {
		return nil, fmt.Errorf("the sessions folder %q, the reviews folder %q or the originals folder %q is not an absolute path", dir, reviews, originals)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the sessions folder: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("check the sessions folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("the sessions folder %s is not a folder", dir)
	}
	if info.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, fmt.Errorf("make the sessions folder private: %w", err)
		}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve the sessions folder: %w", err)
	}
	if err := unix.Access(real, unix.W_OK|unix.X_OK); err != nil {
		return nil, fmt.Errorf("the sessions folder %s can't be written to: %w", real, err)
	}
	return &Store{dir: dir, real: real, reviews: reviews, originals: originals, snapshots: snapshots}, nil
}

func (s *Store) NetworkWarning() string {
	name, ok := networkFilesystem(s.dir)
	if !ok {
		return ""
	}
	return fmt.Sprintf("the sessions folder %s is on a network filesystem (%s), where locking may not hold; two Zest processes could then write one session", s.dir, name)
}

func (s *Store) paths(id string) (string, string, error) {
	if !domain.ValidSessionID(id) {
		return "", "", fmt.Errorf("%q is %w", id, domain.ErrInvalidID)
	}
	return filepath.Join(s.dir, id+journalSuffix), filepath.Join(s.dir, id+lockSuffix), nil
}

func (s *Store) Exists(id string) (bool, error) {
	path, _, err := s.paths(id)
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

func (s *Store) Reserve(id string) (ports.Reservation, error) {
	path, lockPath, err := s.paths(id)
	if err != nil {
		return nil, err
	}
	lock, err := lockNewSession(lockPath, id)
	if err != nil {
		return nil, err
	}
	return &Reservation{store: s, id: id, path: path, lockPath: lockPath, lock: lock}, nil
}

type Reservation struct {
	store    *Store
	id       string
	path     string
	lockPath string
	lock     *os.File
	created  bool
	released bool
}

var _ ports.Reservation = (*Reservation)(nil)

func (r *Reservation) Create(h domain.Header, copied []domain.Entry) (ports.Journal, error) {
	if r.created || r.released {
		return nil, fmt.Errorf("session %s is already created or released", r.id)
	}
	if h.SessionID != r.id {
		return nil, fmt.Errorf("the header names session %s, but session %s is reserved", h.SessionID, r.id)
	}
	line, err := encodeHeader(h)
	if err != nil {
		return nil, fmt.Errorf("encode the session header: %w", err)
	}
	f, err := os.OpenFile(r.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create the journal of session %s: %w", r.id, err)
	}
	fail := func(err error) (ports.Journal, error) {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close the journal of session %s: %w", r.id, cerr))
		}
		if rerr := os.Remove(r.path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove the journal of session %s: %w", r.id, rerr))
		}
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(fmt.Errorf("make the journal private: %w", err))
	}
	if _, err := f.Write(line); err != nil {
		return fail(fmt.Errorf("write the session header: %w", err))
	}
	if err := f.Sync(); err != nil {
		return fail(fmt.Errorf("sync the session header: %w", err))
	}
	j := &Journal{file: f, lock: r.lock, id: r.id}
	for _, e := range copied {
		if err := j.write(e, false); err != nil {
			return fail(fmt.Errorf("copy the forked records: %w", err))
		}
	}
	if len(copied) > 0 {
		if err := f.Sync(); err != nil {
			return fail(fmt.Errorf("sync the forked records: %w", err))
		}
	}
	if err := syncDir(r.store.dir); err != nil {
		return fail(fmt.Errorf("sync the sessions folder: %w", err))
	}
	r.created = true
	return j, nil
}

func (r *Reservation) Release() error {
	if r.created || r.released {
		return nil
	}
	r.released = true
	err := r.store.removeFiles(r.id)
	return errors.Join(err, removeLock(r.lockPath, r.id), unlock(r.lock, r.id))
}

func (s *Store) Open(id string) (domain.Loaded, ports.Journal, error) {
	path, lockPath, err := s.paths(id)
	if err != nil {
		return domain.Loaded{}, nil, err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return domain.Loaded{}, nil, fmt.Errorf("%w %s", domain.ErrNotFound, id)
	}
	lock, err := lockSession(lockPath, id)
	if err != nil {
		return domain.Loaded{}, nil, err
	}
	f, err := openToContinue(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = fmt.Errorf("%w %s", domain.ErrNotFound, id)
		} else {
			err = fmt.Errorf("session %s %s; %s", id, whyUnreadable(err), openAdvice(err, path))
		}
		return domain.Loaded{}, nil, errors.Join(err, unlock(lock, id))
	}
	fail := func(err error) (domain.Loaded, ports.Journal, error) {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close the journal of session %s: %w", id, cerr))
		}
		return domain.Loaded{}, nil, errors.Join(err, unlock(lock, id))
	}
	info, err := f.Stat()
	if err != nil {
		return fail(fmt.Errorf("check session %s: %w", id, err))
	}
	if !info.Mode().IsRegular() {
		return fail(fmt.Errorf("session %s: its journal is not a regular file", id))
	}
	loaded, valid, err := parse(f)
	if err != nil {
		return fail(fmt.Errorf("session %s: %w", id, err))
	}
	if loaded.Header.SessionID != id {
		return fail(fmt.Errorf("session %s: %w: its header names session %s", id, domain.ErrDamaged, loaded.Header.SessionID))
	}
	if err := loaded.Header.CanContinue(); err != nil {
		return fail(fmt.Errorf("session %s %w", id, err))
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(fmt.Errorf("session %s: make its journal private: %w", id, err))
	}
	if err := privateOutputs(filepath.Join(s.dir, id+outputSuffix)); err != nil {
		return fail(fmt.Errorf("session %s: %w", id, err))
	}
	j := &Journal{file: f, lock: lock, id: id}
	if loaded.DroppedBytes > 0 {
		j.cutAt = valid
	}
	if n := len(loaded.Entries); n > 0 {
		j.seq = loaded.Entries[n-1].Seq
		j.lastID = loaded.Entries[n-1].ID
	}
	return loaded, j, nil
}

func (s *Store) Peek(id string) (_ domain.Loaded, err error) {
	path, lockPath, err := s.paths(id)
	if err != nil {
		return domain.Loaded{}, err
	}
	lock, err := lockSession(lockPath, id)
	if err != nil {
		return domain.Loaded{}, err
	}
	defer func() { err = errors.Join(err, unlock(lock, id)) }()
	f, _, err := openForReading(path)
	if err != nil {
		return domain.Loaded{}, fmt.Errorf("session %s: %w", id, err)
	}
	loaded, err := parseIndexed(f)
	if err != nil {
		err = fmt.Errorf("session %s: %w", id, err)
	}
	if cerr := f.Close(); cerr != nil {
		err = errors.Join(err, fmt.Errorf("close the journal of session %s: %w", id, cerr))
	}
	return loaded, err
}

func parse(r io.Reader) (domain.Loaded, int64, error) {
	var loaded domain.Loaded
	br := bufio.NewReader(r)
	var valid int64
	for lineNo := 1; ; lineNo++ {
		line, complete, err := readLine(br)
		if err != nil {
			return domain.Loaded{}, 0, fmt.Errorf("read line %d: %w", lineNo, err)
		}
		if !complete {
			if lineNo == 1 {
				return domain.Loaded{}, 0, incompleteHeader(line)
			}
			loaded.DroppedBytes = len(line)
			return loaded, valid, nil
		}
		if err := parseLine(&loaded, lineNo, line); err != nil {
			return domain.Loaded{}, 0, err
		}
		valid += int64(len(line)) + 1
	}
}

func parseLine(loaded *domain.Loaded, lineNo int, line []byte) error {
	if lineNo == 1 {
		h, err := parseHeader(line)
		if err != nil {
			return err
		}
		loaded.Header = h
		return nil
	}
	prevSeq, prevID := lastEntry(loaded.Entries)
	e, err := checkedEntry(lineNo, line, prevSeq, prevID, entryDecoder(loaded.Header))
	if err != nil {
		return err
	}
	loaded.Entries = append(loaded.Entries, e)
	return nil
}

func entryDecoder(h domain.Header) func([]byte) (domain.Entry, error) {
	if h.Older() {
		return decodeOlderEntry
	}
	return decodeEntry
}

func parseHeader(line []byte) (domain.Header, error) {
	h, err := decodeHeader(line)
	if err != nil {
		if errors.Is(err, domain.ErrNewerSchema) {
			return domain.Header{}, err
		}
		return domain.Header{}, fmt.Errorf("%w: line 1: %w", domain.ErrDamaged, err)
	}
	return h, nil
}

func checkedEntry(lineNo int, line []byte, prevSeq int64, prevID string, decode func([]byte) (domain.Entry, error)) (domain.Entry, error) {
	e, err := decode(line)
	if err != nil {
		return domain.Entry{}, fmt.Errorf("%w: line %d: %w", domain.ErrDamaged, lineNo, err)
	}
	if err := e.Follows(prevSeq, prevID); err != nil {
		return domain.Entry{}, fmt.Errorf("%w: line %d: %w", domain.ErrDamaged, lineNo, err)
	}
	return e, nil
}

func (s *Store) List() ([]domain.Summary, error) {
	ids, err := SavedIDs(s.dir)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Summary, len(ids))
	eachInParallel(len(ids), func(i int) { out[i] = s.summarize(ids[i]) })
	sort.Slice(out, func(i, j int) bool {
		return newerActivity(out[i].LastActivity, out[i].ID, out[j].LastActivity, out[j].ID)
	})
	return out, nil
}

func SavedIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read the sessions folder: %w", err)
	}
	var ids []string
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), journalSuffix)
		if ok && domain.ValidSessionID(id) && entry.Type().IsRegular() {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func newerActivity(at time.Time, id string, otherAt time.Time, otherID string) bool {
	if !at.Equal(otherAt) {
		return at.After(otherAt)
	}
	return id > otherID
}

func (s *Store) summarize(id string) (sum domain.Summary) {
	sum = domain.Summary{ID: id}
	f, info, err := openForReading(filepath.Join(s.dir, id+journalSuffix))
	if err != nil {
		sum.Unreadable = errors.New(whyUnreadable(err))
		return sum
	}
	defer closeSummarized(f, &sum)
	changed := info.ModTime().UTC()
	sum.LastActivity = changed
	r := bufio.NewReader(f)
	var loaded domain.Loaded
	headerLine, complete, err := readLine(r)
	if err != nil {
		sum.Unreadable = err
		return sum
	}
	if !complete {
		sum.Unreadable = incompleteHeader(headerLine)
		return sum
	}
	if err := parseLine(&loaded, 1, headerLine); err != nil {
		sum.Root, sum.Unreadable = newerRoot(headerLine, err), err
		return sum
	}
	h := loaded.Header
	sum.Older = h.Older()
	sum.Root, sum.Model, sum.Created, sum.ForkedFrom = h.Root, h.Model, h.Created, h.ForkedFrom
	headerEnd := int64(len(headerLine)) + 1
	for lineNo := 2; sum.FirstPrompt == ""; lineNo++ {
		l, err := readCappedLine(r, maxIndexedLine)
		if err != nil {
			sum.Unreadable = err
			return sum
		}
		if !l.complete {
			break
		}
		if l.truncated {
			prevSeq, prevID := lastEntry(loaded.Entries)
			e, err := longEnvelope(lineNo, l, prevSeq, prevID)
			if err != nil {
				sum.Unreadable = err
				return sum
			}
			switch e.Type {
			case domain.RecordUserMessage:
				sum.FirstPrompt = longPromptLabel(l.size)
			case domain.RecordReview:
				sum.FirstPrompt = reviewCommand
			case domain.RecordAgent:
				sum.FirstPrompt = agentCommand
			case domain.RecordUserCommand:
				sum.FirstPrompt = OwnCommandMark
			}
			break
		}
		line := l.head
		if err := parseLine(&loaded, lineNo, line); err != nil {
			sum.Unreadable = err
			return sum
		}
		sum.FirstPrompt = firstAction(loaded.Entries[len(loaded.Entries)-1])
	}
	sum.LastActivity = h.Created
	decode := entryDecoder(h)
	end := info.Size()
	for {
		line, start, err := lastCompleteLine(f, end, headerEnd)
		if err != nil {
			sum.LastActivity, sum.Unreadable = changed, err
			return sum
		}
		if line == nil {
			return sum
		}
		e, err := decode(line)
		if err != nil {
			sum.LastActivity, sum.Unreadable = changed, fmt.Errorf("%w: the line at byte %d: %w", domain.ErrDamaged, start, err)
			return sum
		}
		if e.Type == domain.RecordUndo && sum.LastUndo.IsZero() {
			sum.LastUndo = e.Time
		}
		if e.RunID != "" {
			sum.LastActivity = e.Time
			return sum
		}
		end = start
	}
}

func openAdvice(err error, path string) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "fix the permissions of " + path + " to open it"
	case errors.Is(err, unix.ELOOP):
		return path + " is a link: put the session's own file back in its place to open it"
	}
	return "its file is " + path
}

func whyUnreadable(err error) string {
	if path, ok := errors.AsType[*fs.PathError](err); ok {
		return "can't be read: " + path.Err.Error()
	}
	return err.Error()
}

func openToContinue(path string) (*os.File, error) {
	open := func() (*os.File, error) {
		return os.OpenFile(path, os.O_RDWR|os.O_APPEND|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	}
	f, err := open()
	if !errors.Is(err, fs.ErrPermission) {
		return f, err
	}
	if info, lerr := os.Lstat(path); lerr != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(err, lerr)
	}
	readable, _, err := openForReading(path)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(readable.Chmod(0o600), readable.Close()); err != nil {
		return nil, notMadeWritable(err)
	}
	if f, err = open(); errors.Is(err, fs.ErrPermission) {
		return nil, notMadeWritable(err)
	}
	return f, err
}

func notMadeWritable(err error) error {
	if perr, ok := errors.AsType[*fs.PathError](err); ok {
		err = perr.Err
	}
	return fmt.Errorf("can't be made writable: %w", err)
}

func openForReading(path string) (*os.File, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close %s: %w", path, cerr))
		}
		return nil, nil, err
	}
	return f, info, nil
}

func closeSummarized(f *os.File, sum *domain.Summary) {
	if err := f.Close(); err != nil && sum.Unreadable == nil {
		sum.Unreadable = fmt.Errorf("close %s: %w", f.Name(), err)
	}
}

func readLine(r *bufio.Reader) ([]byte, bool, error) {
	line, err := r.ReadBytes('\n')
	switch {
	case err == nil:
		return line[:len(line)-1], true, nil
	case errors.Is(err, io.EOF):
		return line, false, nil
	}
	return nil, false, err
}

func incompleteHeader(rest []byte) error {
	if len(rest) == 0 {
		return fmt.Errorf("%w: the journal is empty", domain.ErrDamaged)
	}
	return fmt.Errorf("%w: the header line is incomplete", domain.ErrDamaged)
}

func lastCompleteLine(f *os.File, size, from int64) ([]byte, int64, error) {
	const chunk = 64 << 10
	var tail []byte
	off := size
	end := -1
	for {
		if end < 0 {
			end = bytes.LastIndexByte(tail, '\n')
		}
		if end >= 0 {
			if start := bytes.LastIndexByte(tail[:end], '\n'); start >= 0 {
				return tail[start+1 : end], off + int64(start) + 1, nil
			}
		}
		if off <= from {
			break
		}
		n := min(int64(chunk), off-from)
		off -= n
		buf := make([]byte, n, n+int64(len(tail)))
		if _, err := f.ReadAt(buf, off); err != nil {
			return nil, 0, err
		}
		tail = append(buf, tail...)
		if end >= 0 {
			end += int(n)
		}
	}
	if end < 0 {
		return nil, 0, nil
	}
	return tail[:end], off, nil
}

func inspect(path, id string) (sum domain.Summary) {
	sum = domain.Summary{ID: id}
	f, info, err := openForReading(path)
	if err != nil {
		sum.Unreadable = err
		return sum
	}
	defer closeSummarized(f, &sum)
	sum.LastActivity = info.ModTime().UTC()
	loaded, _, err := parse(f)
	if err != nil {
		sum.Unreadable = err
		return sum
	}
	sum.Root, sum.Model, sum.Created, sum.ForkedFrom = loaded.Header.Root, loaded.Header.Model, loaded.Header.Created, loaded.Header.ForkedFrom
	sum.LastActivity = loaded.Header.Created
	for _, e := range loaded.Entries {
		if e.RunID != "" {
			sum.LastActivity = e.Time
		}
		if sum.FirstPrompt == "" {
			sum.FirstPrompt = firstAction(e)
		}
	}
	return sum
}

const (
	reviewCommand = "/review"
	agentCommand  = "/agent"

	OwnCommandMark = "!"
)

func firstAction(e domain.Entry) string {
	switch {
	case e.Type == domain.RecordUserMessage:
		return domain.FirstLine(e.Prompt(instructionsdomain.StripBlocks), 0)
	case e.Type == domain.RecordReview && e.Review.Focus != "":
		return domain.FirstLine(reviewCommand+" "+e.Review.Focus, 0)
	case e.Type == domain.RecordReview:
		return reviewCommand
	case e.Type == domain.RecordAgent:
		return domain.FirstLine(agentCommand+" "+e.AgentRun.Name+" "+e.AgentRun.Task, 0)
	case e.Type == domain.RecordUserCommand:
		return domain.FirstLine(OwnCommandMark+e.OwnCommand.Command, 0)
	}
	return ""
}

func (s *Store) Remove(id string) error {
	_, err := s.remove(id, nil)
	return err
}

func (s *Store) RemoveIf(id string, due func(domain.Summary) bool) (bool, error) {
	return s.remove(id, due)
}

func (s *Store) remove(id string, due func(domain.Summary) bool) (_ bool, err error) {
	path, lockPath, err := s.paths(id)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%w %s", domain.ErrNotFound, id)
	}
	lock, err := lockSession(lockPath, id)
	if err != nil {
		return false, err
	}
	defer func() {
		err = errors.Join(err, unlock(lock, id))
	}()
	if due != nil && !due(inspect(path, id)) {
		return false, nil
	}
	if err := s.removeFiles(id); err != nil {
		return false, err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("%w %s", domain.ErrNotFound, id)
		}
		return false, fmt.Errorf("delete session %s: %w", id, err)
	}
	if err := removeLock(lockPath, id); err != nil {
		return true, errors.Join(err, syncDir(s.dir))
	}
	return true, syncDir(s.dir)
}

type sessionFolder struct {
	path, name string
}

func (s *Store) folders(id string) []sessionFolder {
	return []sessionFolder{
		{filepath.Join(s.dir, id+outputSuffix), "saved outputs"},
		{filepath.Join(s.originals, id), "filtered calls' originals"},
		{filepath.Join(s.reviews, id), "saved reviews"},
	}
}

func (s *Store) Files(id string) ([]string, error) {
	journal, lock, err := s.paths(id)
	if err != nil {
		return nil, err
	}
	paths := []string{journal, lock}
	for _, f := range s.folders(id) {
		paths = append(paths, f.path)
	}
	for _, f := range sideFiles {
		path, err := s.sidePath(f, id)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	leftovers, err := s.sideLeftovers(id)
	if err != nil {
		return nil, err
	}
	return append(paths, leftovers...), nil
}

func (s *Store) removeFiles(id string) error {
	for _, f := range s.folders(id) {
		if err := os.RemoveAll(f.path); err != nil {
			return fmt.Errorf("delete the %s of session %s: %w", f.name, id, err)
		}
	}
	if err := s.snapshots.Remove(id); err != nil {
		return err
	}
	for _, f := range sideFiles {
		if err := s.removeSideFile(f, id); err != nil {
			return err
		}
	}
	return s.removeSideLeftovers(id)
}

func (s *Store) Orphans() ([]string, error) {
	snapshots, err := s.snapshots.IDs()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("list the sessions folder: %w", err)
	}
	seen := map[string]bool{}
	var ids []string
	add := func(id string) error {
		if seen[id] || !domain.ValidSessionID(id) {
			return nil
		}
		seen[id] = true
		_, err := os.Lstat(filepath.Join(s.dir, id+journalSuffix))
		if errors.Is(err, fs.ErrNotExist) {
			ids = append(ids, id)
			return nil
		}
		if err != nil {
			return fmt.Errorf("checking the journal of session %s: %w", id, err)
		}
		return nil
	}
	for _, id := range snapshots {
		if err := add(id); err != nil {
			return nil, err
		}
	}
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), lockSuffix); ok {
			if err := add(id); err != nil {
				return nil, err
			}
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (s *Store) RemoveOrphan(id string) (_ bool, err error) {
	path, lockPath, err := s.paths(id)
	if err != nil {
		return false, err
	}
	snapshots, err := s.snapshots.IDs()
	if err != nil {
		return false, err
	}
	_, lockErr := os.Lstat(lockPath)
	if !slices.Contains(snapshots, id) && errors.Is(lockErr, fs.ErrNotExist) {
		return false, nil
	}
	lock, err := lockSession(lockPath, id)
	if err != nil {
		return false, err
	}
	defer func() {
		err = errors.Join(err, unlock(lock, id))
	}()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := s.removeFiles(id); err != nil {
		return false, err
	}
	if err := removeLock(lockPath, id); err != nil {
		return true, errors.Join(err, syncDir(s.dir))
	}
	return true, syncDir(s.dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	return errors.Join(syncErr, closeErr)
}

func (s *Store) Transcript(id string) (domain.Loaded, error) {
	if !domain.ValidSessionID(id) {
		return domain.Loaded{}, fmt.Errorf("%q is %w", id, domain.ErrInvalidID)
	}
	loaded, err := readJournal(filepath.Join(s.dir, id+journalSuffix))
	if err != nil {
		return domain.Loaded{}, fmt.Errorf("reading session %s: %w", id, err)
	}
	return loaded, nil
}

type historyPrompt struct {
	at      time.Time
	seq     int64
	text    string
	command bool
	paths   []string
}

type historyJournal struct {
	id           string
	root         string
	lastActivity time.Time
	prompts      []historyPrompt
}

func (s *Store) Prompts(root string, limit int) ([]domain.PastPrompt, []error, error) {
	if limit <= 0 {
		return nil, nil, nil
	}
	ids, err := SavedIDs(s.dir)
	if err != nil {
		return nil, nil, err
	}
	read := make([]historyJournal, len(ids))
	errs := make([]error, len(ids))
	eachInParallel(len(ids), func(i int) { read[i], errs[i] = s.readPrompts(ids[i], root) })
	var skipped []error
	var journals []historyJournal
	for i, id := range ids {
		j, err := read[i], errs[i]
		switch {
		case j.root != "" && j.root != root:
		case err != nil:
			skipped = append(skipped, fmt.Errorf("session %s: %w", id, err))
		default:
			journals = append(journals, j)
		}
	}
	sort.Slice(journals, func(i, k int) bool {
		return newerActivity(journals[i].lastActivity, journals[i].id, journals[k].lastActivity, journals[k].id)
	})
	type placed struct {
		historyPrompt
		session string
	}
	var all []placed
	for _, j := range journals {
		for _, p := range j.prompts {
			all = append(all, placed{historyPrompt: p, session: j.id})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	var out []domain.PastPrompt
	for _, p := range all {
		if len(out) == 0 || out[len(out)-1].Text != p.text || out[len(out)-1].Command != p.command {
			out = append(out, domain.PastPrompt{Text: p.text, Command: p.command})
		}
		last := &out[len(out)-1]
		last.Paths = p.paths
		last.Places = append(last.Places, domain.PromptPlace{Session: p.session, Seq: p.seq})
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, skipped, nil
}

func (s *Store) readPrompts(id, root string) (j historyJournal, err error) {
	j.id = id
	f, _, err := openForReading(filepath.Join(s.dir, id+journalSuffix))
	if err != nil {
		return j, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close %s: %w", f.Name(), cerr))
		}
	}()
	r := bufio.NewReader(f)
	line, complete, err := readLine(r)
	if err != nil {
		return j, err
	}
	if !complete {
		return j, incompleteHeader(line)
	}
	h, err := parseHeader(line)
	if err != nil {
		return j, err
	}
	j.root, j.lastActivity = h.Root, h.Created
	if h.Root != root {
		return j, nil
	}
	var prevSeq int64
	prevID := ""
	envelope, full := decodeEnvelope, decodeEntry
	if h.Older() {
		envelope, full = decodeOlderEntry, decodeOlderEntry
	}
	for lineNo := 2; ; lineNo++ {
		l, err := readCappedLine(r, maxIndexedLine)
		if err != nil {
			return j, err
		}
		if !l.complete {
			return j, nil
		}
		if l.truncated {
			e, err := longEnvelope(lineNo, l, prevSeq, prevID)
			if err != nil {
				return j, err
			}
			prevSeq, prevID, j.lastActivity = e.Seq, e.ID, e.Time
			continue
		}
		line := l.head
		e, err := checkedEntry(lineNo, line, prevSeq, prevID, envelope)
		if err != nil {
			return j, err
		}
		prevSeq, prevID, j.lastActivity = e.Seq, e.ID, e.Time
		if e.Type != domain.RecordUserMessage && e.Type != domain.RecordUserCommand {
			continue
		}
		if e, err = checkedEntry(lineNo, line, e.Seq-1, e.ParentID, full); err != nil {
			return j, err
		}
		if e.ParentCallID != "" {
			continue
		}
		if e.Type == domain.RecordUserCommand {
			j.prompts = append(j.prompts, historyPrompt{at: e.Time, seq: e.Seq, text: OwnCommandMark + e.OwnCommand.Command, command: true})
			continue
		}
		if text := e.Prompt(instructionsdomain.StripBlocks); strings.TrimSpace(text) != "" {
			j.prompts = append(j.prompts, historyPrompt{at: e.Time, seq: e.Seq, text: text, paths: conversation.ImagePaths(e.Images)})
		}
	}
}

func (s *Store) InUse(id string) (bool, error) {
	_, lockPath, err := s.paths(id)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(lockPath); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("checking the lock file of session %s: %w", id, err)
	}
	lock, err := lockSession(lockPath, id)
	if errors.Is(err, domain.ErrLocked) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, unlock(lock, id)
}

func (s *Store) Read(id string) (domain.Loaded, error) {
	if !domain.ValidSessionID(id) {
		return domain.Loaded{}, fmt.Errorf("%q is %w", id, domain.ErrInvalidID)
	}
	return readJournal(filepath.Join(s.dir, id+journalSuffix))
}

func readJournal(path string) (_ domain.Loaded, err error) {
	f, _, err := openForReading(path)
	if err != nil {
		return domain.Loaded{}, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close %s: %w", path, cerr))
		}
	}()
	loaded, _, err := parse(f)
	return loaded, err
}

const parallelReads = 8

func eachInParallel(n int, read func(int)) {
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(n, parallelReads) {
		wg.Go(func() {
			for i := range next {
				read(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}
