package gitdir

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

var errUndoingFormat = errors.New("the record of a stopped undo has a format Zest can't read")

type place struct {
	path  string
	inode uint64
	mark  string
}

func (p place) isKnownAs(other place) bool {
	return p.inode == other.inode && p.mark == other.mark && (p.mark != noMark || p.path == other.path)
}

func (p place) tookNumberOf(other place) bool {
	return p.inode == other.inode && p.mark != other.mark
}

func (p place) mayBe(other place) bool {
	return p.path == other.path || p.inode == other.inode && p.mark == other.mark
}

func placeOf(root string) (place, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return place{}, fmt.Errorf("finding the project folder: %w", err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return place{}, fmt.Errorf("finding the project folder: %w", err)
	}
	mark, err := markOf(real, info)
	if err != nil {
		return place{}, fmt.Errorf("finding the disk and the age of the project folder: %w", err)
	}
	return place{path: real, inode: inodeOf(info), mark: mark}, nil
}

type finishing struct {
	here    place
	own     bool
	ended   bool
	unnoted []string
	touched map[string]bool
}

func (f finishing) deleting() bool {
	return f.here.path == ""
}

func (f finishing) concerns() bool {
	return f.own || f.deleting()
}

type leftover struct {
	path     string
	record   string
	tellOnce bool
	told     string
}

func notClearedError(left []leftover) error {
	if len(left) == 0 {
		return nil
	}
	return fmt.Errorf("a stopped undo left files that Zest can't clear: %s; a file that ends in %s is your version: put its folder back or open it and start Zest again, or rename the file yourself; any other is a copy you can delete", strings.Join(pathsOf(left), ", "), asideSuffix)
}

func pathsOf(left []leftover) []string {
	var paths []string
	for _, l := range left {
		if !slices.Contains(paths, l.path) {
			paths = append(paths, l.path)
		}
	}
	return paths
}

func (r *Repo) tell(left []leftover) []string {
	for _, l := range left {
		if err := l.noteTold(); err != nil {
			r.left(r.id, err)
		}
	}
	return pathsOf(left)
}

func leftUnder(record string) leftover {
	tag := strings.TrimPrefix(filepath.Base(record), undoingPrefix)
	return leftover{path: partPrefix + tag + "-*", record: record}
}

func (l leftover) noteTold() error {
	if !l.tellOnce {
		return nil
	}
	return holdRecord(l.record, func(file *os.File) error {
		if l.told == "" {
			return removeRecord(l.record)
		}
		return appendTo(file, l.told)
	})
}

func undoRecords(gitDir string) ([]string, error) {
	return filesIn(gitDir, func(name string) bool { return strings.HasPrefix(name, undoingPrefix) })
}

func finishStopped(gitDir string, f finishing) (left []leftover, err error) {
	records, err := undoRecords(gitDir)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, path := range records {
		opened := false
		err := holdRecord(path, func(file *os.File) error {
			opened = true
			stuck, err := finishRecord(file, gitDir, f)
			left = append(left, stuck...)
			return err
		})
		if err != nil && !opened && f.concerns() {
			left = append(left, leftUnder(path))
		}
		errs = append(errs, err)
	}
	return left, errors.Join(errs...)
}

func holdRecord(path string, work func(file *os.File) error) (err error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening the record of a stopped undo: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := lockFile(file, syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return nil
	} else if err != nil {
		return fmt.Errorf("holding the record of a stopped undo: %w", err)
	}
	return work(file)
}

func finishRecord(file *os.File, gitDir string, f finishing) (left []leftover, err error) {
	path, deleting := file.Name(), f.deleting()
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("reading the record of a stopped undo: %w", err)
	}
	header, entries, err := readUndoing(file)
	if errors.Is(err, errUndoingFormat) {
		if f.concerns() {
			unread := leftUnder(path)
			unread.tellOnce = true
			left = append(left, unread)
		}
		return left, err
	}
	if err != nil {
		return nil, err
	}
	if header.tag == "" {
		return nil, removeRecord(path)
	}
	if len(entries) == 0 && !f.ended {
		return nil, nil
	}
	root := f.here.path
	if deleting {
		root = header.root.path
	} else if !f.own && !f.here.mayBe(header.root) {
		return nil, nil
	}
	p, err := openProject(root, false)
	if deleting && errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("a stopped undo worked in %s, which is gone; if you moved it, a file named %s… may still be in it", root, partPrefix+header.tag)
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, p.close()) }()
	here := f.here
	if deleting {
		if here, err = placeOf(root); err != nil {
			return nil, err
		}
	}
	s := &stoppedUndo{undoHeader: header, kept: newKeptFolder(gitDir, header.number), project: p, record: file, deleting: deleting, known: f.ended || here.isKnownAs(header.root), otherFolder: here.tookNumberOf(header.root)}
	damaged := s.read(append(entries, f.unnoted...))
	if f.ended {
		s.files = slices.DeleteFunc(s.files, func(file *recordedFile) bool { return !f.touched[file.name] })
	}
	if err := s.finish(); err != nil {
		return s.left, errors.Join(damaged, fmt.Errorf("clearing what a stopped undo left in %s: %w", root, err))
	}
	if s.pending || !s.known {
		return s.left, damaged
	}
	gone, err := s.kept.removeEmpty()
	if err != nil {
		return nil, errors.Join(damaged, err)
	}
	if !gone && !f.ended {
		if err := file.Truncate(int64(len(record(header.fields()...)))); err != nil {
			return nil, errors.Join(damaged, fmt.Errorf("shortening the record of a stopped undo: %w", err))
		}
		return nil, damaged
	}
	return nil, errors.Join(damaged, removeRecord(path))
}

func removeRecord(path string) error {
	if err := removeIfThere(path); err != nil {
		return fmt.Errorf("removing the record of a stopped undo: %w", err)
	}
	return nil
}

func readUndoing(file io.Reader) (undoHeader, []string, error) {
	body, err := io.ReadAll(file)
	if err != nil {
		return undoHeader{}, nil, fmt.Errorf("reading the record of a stopped undo: %w", err)
	}
	if len(body) == 0 {
		return undoHeader{}, nil, nil
	}
	fields := strings.Split(string(body), "\x00")
	fields = fields[:len(fields)-1]
	if len(fields) < recordFields {
		return undoHeader{}, nil, errUndoingFormat
	}
	header, err := parseUndoHeader(fields)
	if err != nil {
		return undoHeader{}, nil, err
	}
	return header, fields[recordFields:], nil
}

type earlierUndos struct {
	finished []string
	unusable []string
}

func (r *Repo) keptNumber(gitDir, task string) (earlier earlierUndos, number int, err error) {
	records, err := undoRecords(gitDir)
	if err != nil {
		return earlierUndos{}, 0, err
	}
	last := 0
	for _, path := range records {
		header, begun, free, err := lookAtRecord(path)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errUndoingFormat) {
			continue
		}
		if err != nil {
			r.left(r.id, fmt.Errorf("passing over the record of a stopped undo: %w", err))
			continue
		}
		last = max(last, header.number)
		if header.task != task || !free {
			continue
		}
		if kept := newKeptFolder(gitDir, header.number); kept.takesFiles() {
			number = max(number, header.number)
		} else {
			earlier.unusable = append(earlier.unusable, kept.path)
		}
		if !begun {
			earlier.finished = append(earlier.finished, path)
		}
	}
	next, err := nextKeptNumber(gitDir, last)
	if number == 0 {
		number = next
	}
	return earlier, number, err
}

func lookAtRecord(path string) (header undoHeader, begun, free bool, err error) {
	file, err := os.Open(path)
	if err != nil {
		return undoHeader{}, false, false, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	header, entries, err := readUndoing(file)
	if err != nil {
		return undoHeader{}, false, false, err
	}
	err = lockFile(file, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return header, len(entries) > 0, false, nil
	}
	return header, len(entries) > 0, err == nil, err
}

type stoppedUndo struct {
	undoHeader
	kept        *keptFolder
	project     *project
	record      *os.File
	deleting    bool
	known       bool
	otherFolder bool
	noted       int64
	files       []*recordedFile
	folders     []*recordedFolder
	damaged     bool
	left        []leftover
	pending     bool
}

type recordedFile struct {
	name   string
	at     int
	whole  bool
	taken  bool
	folder uint64
	told   bool
	gone   bool
	lone   bool

	part       bool
	partFolder uint64
	partGone   bool
}

type recordedFolder struct {
	entry   string
	mark    string
	name    string
	inode   uint64
	now     fs.FileMode
	final   fs.FileMode
	empty   bool
	changed bool
	err     error
}

func readFolder(entry string) (*recordedFolder, bool) {
	mark, rest := entry[:1], entry[1:]
	var modes [2]uint64
	var modeErrs [2]error
	if mark != emptiedMark {
		for i := range modes {
			var mode string
			mode, rest, _ = strings.Cut(rest, " ")
			modes[i], modeErrs[i] = strconv.ParseUint(mode, 8, 32)
		}
	}
	number, name, found := strings.Cut(rest, " ")
	inode, err := strconv.ParseUint(number, 10, 64)
	f := &recordedFolder{entry: entry, mark: mark, name: strings.TrimSuffix(name, "/"), inode: inode, now: goMode(uint32(modes[0])), final: goMode(uint32(modes[1]))}
	return f, found && errors.Join(err, modeErrs[0], modeErrs[1]) == nil
}

func (s *stoppedUndo) read(entries []string) error {
	files := map[int]*recordedFile{}
	damaged, told := 0, false
	for i, entry := range entries {
		mark, rest := entry[:min(1, len(entry))], entry[min(1, len(entry)):]
		switch mark {
		case fileMark:
			files[i] = &recordedFile{name: rest, at: i}
		case openedMark, madeMark, emptiedMark:
			f, ok := readFolder(entry)
			if !ok {
				damaged++
				continue
			}
			s.folders = append(s.folders, f)
		case foldersMark:
			s.folders = nil
		case takenMark, settledMark, partMark, partGoneMark, toldMark:
			if entry == damageToldMark {
				told = true
			} else if !follow(files, mark, rest) {
				damaged++
			}
		default:
			damaged++
		}
	}
	for _, i := range slices.Sorted(maps.Keys(files)) {
		s.files = append(s.files, files[i])
	}
	s.damaged = damaged > 0 && !told
	if damaged > 0 {
		return fmt.Errorf("%w in %d of its entries; the others were followed", errUndoingFormat, damaged)
	}
	return nil
}

func follow(files map[int]*recordedFile, mark, rest string) bool {
	number, folder, _ := strings.Cut(rest, " ")
	at, err := strconv.Atoi(number)
	f := files[at]
	if err != nil || f == nil {
		return false
	}
	switch mark {
	case takenMark:
		f.whole, f.taken = true, true
		f.folder, err = strconv.ParseUint(folder, 10, 64)
	case settledMark:
		f.taken = false
	case partMark:
		f.part = true
		f.partFolder, err = strconv.ParseUint(folder, 10, 64)
	case partGoneMark:
		f.part = false
	case toldMark:
		f.told = true
	}
	return err == nil
}

func (s *stoppedUndo) finish() error {
	if err := s.findEmptied(); err != nil {
		return err
	}
	var errs []error
	for _, f := range s.files {
		errs = append(errs, s.finishFile(f))
	}
	if s.known {
		errs = append(errs, s.placeLoneCopies())
		s.nameLeft()
	}
	if !s.known && s.otherFolder {
		return fewErrors(errs)
	}
	for _, f := range s.folders {
		if f.empty {
			f.err = s.finishEmptied(f.name)
		}
	}
	for _, f := range slices.Backward(s.folders) {
		if f.mark != emptiedMark {
			f.err = s.finishFolder(f)
		}
	}
	return fewErrors(append(errs, s.noteFolders()...))
}

func (s *stoppedUndo) noteFolders() []error {
	var errs []error
	open := []string{foldersMark}
	for _, f := range s.folders {
		errs = append(errs, f.err)
		if f.err != nil || !s.known && !f.changed {
			open = append(open, f.entry)
		}
	}
	if len(open) <= len(s.folders) {
		errs = append(errs, appendTo(s.record, open...))
	}
	return errs
}

func (s *stoppedUndo) finishFile(f *recordedFile) error {
	part, aside := path.Join(path.Dir(f.name), s.part(f.at)), path.Join(path.Dir(f.name), s.aside(f.at))
	copied, keptErr := s.wholeCopy(s.taking(f))
	f.taken = f.taken || copied
	stuck := path.Dir(f.name) + "/"
	if f.taken {
		stuck = aside
	}
	reached, old, made, here := false, false, false, uint64(0)
	err := s.project.within(f.name, func(dir *os.Root, base string) error {
		var oldErr, madeErr error
		old, oldErr = isThere(dir, s.aside(f.at))
		made, madeErr = isThere(dir, s.part(f.at))
		folder, folderErr := dir.Lstat(".")
		if err := errors.Join(oldErr, madeErr, folderErr); err != nil {
			return err
		}
		reached = true
		s.known = s.known || old || made
		here = inodeOf(folder)
		if old {
			stuck = aside
			if keptErr != nil {
				return keptErr
			}
			if err := s.finishAside(dir, s.taking(f), base, made); err != nil {
				return err
			}
		}
		if made {
			stuck = part
			if err := s.finishPart(dir, f, base); err != nil {
				return err
			}
		}
		if !old && !made {
			return nil
		}
		return handOpenedToDisk(dir)
	})
	if err == nil || !reached && isGone(err) {
		f.gone = f.taken && !old && (err != nil || isElsewhere(f.folder, here))
		f.partGone = f.part && !made && (err != nil || isElsewhere(f.partFolder, here))
		f.lone = copied && !old
		return keptErr
	}
	s.left = append(s.left, leftover{path: stuck})
	return err
}

func isElsewhere(noted, here uint64) bool {
	return noted != 0 && noted != here
}

func (s *stoppedUndo) wholeCopy(t *takenFile) (bool, error) {
	if err := removeIfThere(s.kept.halfCopyOf(t)); err != nil {
		return false, err
	}
	return isAt(s.kept.copyOf(t))
}

func (s *stoppedUndo) taking(f *recordedFile) *takenFile {
	return &takenFile{name: f.name, aside: s.aside(f.at)}
}

func (s *stoppedUndo) finishAside(dir *os.Root, t *takenFile, base string, made bool) error {
	if err := removeIfThere(s.kept.copyOf(t)); err != nil {
		return err
	}
	now, same, err := namesOf(dir, base, t.aside)
	if err != nil {
		return err
	}
	if same {
		return dir.Remove(t.aside)
	}
	if now || made && !s.deleting {
		if t.copied, err = s.alreadyKept(dir, t); err != nil {
			return err
		}
	}
	if !t.copied && !now {
		if err := putInto(dir, t.aside, base); !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	if !t.copied {
		if err := s.kept.move(s.project, dir, t); err != nil {
			return err
		}
	}
	if err := s.kept.flush([]*takenFile{t}); err != nil {
		return err
	}
	return s.kept.drop(s.project, dir, t)
}

func namesOf(dir *os.Root, base, aside string) (there, same bool, err error) {
	named, err := dir.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	old, err := dir.Lstat(aside)
	return true, err == nil && os.SameFile(named, old), err
}

func (s *stoppedUndo) alreadyKept(dir *os.Root, t *takenFile) (bool, error) {
	info, err := dir.Lstat(t.aside)
	if err != nil {
		return false, err
	}
	return s.kept.holds(t.name, func(path string, copied fs.FileInfo) (bool, error) {
		same, err := sameContent(dir, t.aside, path, info, copied)
		if same {
			t.moved, t.asRead = path, info
		}
		return same, err
	})
}

func (s *stoppedUndo) finishPart(dir *os.Root, f *recordedFile, base string) error {
	if f.whole {
		if err := putInto(dir, s.part(f.at), base); !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return dir.Remove(s.part(f.at))
}

func (s *stoppedUndo) placeLoneCopies() error {
	var errs []error
	for _, f := range s.files {
		if f.lone {
			t := s.taking(f)
			errs = append(errs, s.kept.moveTo(t, s.kept.copyOf(t)))
		}
	}
	return errors.Join(errs...)
}

func (s *stoppedUndo) nameLeft() {
	if s.damaged {
		s.pending = true
		hidden := leftUnder(s.record.Name())
		hidden.tellOnce, hidden.told = true, damageToldMark
		s.left = append(s.left, hidden)
	}
	for _, f := range s.files {
		for _, left := range []struct {
			gone bool
			name string
		}{{f.gone, s.aside(f.at)}, {f.partGone, s.part(f.at)}} {
			if !left.gone {
				continue
			}
			s.pending = true
			if !f.told {
				s.left = append(s.left, leftover{path: path.Join(path.Dir(f.name), left.name), record: s.record.Name(), tellOnce: true, told: toldMark + strconv.Itoa(f.at)})
			}
		}
	}
}

func isThere(dir *os.Root, name string) (bool, error) {
	_, err := dir.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func isAt(path string) (bool, error) {
	_, err := os.Lstat(path)
	if isGone(err) {
		return false, nil
	}
	return err == nil, err
}

func (s *stoppedUndo) findEmptied() error {
	record, err := s.record.Stat()
	if err != nil {
		return fmt.Errorf("reading the time of a stopped undo's record: %w", err)
	}
	s.noted = record.ModTime().UnixNano()
	for _, f := range s.folders {
		if f.mark != emptiedMark {
			continue
		}
		err := s.project.within(f.name, func(dir *os.Root, base string) error {
			info, err := dir.Lstat(base)
			f.empty = err == nil && info.IsDir() && inodeOf(info) == f.inode && !info.ModTime().After(record.ModTime())
			return err
		})
		if err != nil && !isGone(err) && !errors.Is(err, fs.ErrPermission) {
			f.err = err
		}
	}
	return nil
}

func (s *stoppedUndo) finishEmptied(folder string) error {
	err := s.project.removeFolder(folder)
	if isGone(err) || isFilled(err) || errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

func (s *stoppedUndo) finishFolder(f *recordedFolder) error {
	err := s.project.within(f.name, func(dir *os.Root, base string) error {
		info, err := dir.Lstat(base)
		if err != nil {
			return err
		}
		known := info
		if f.mark == madeMark {
			if known, err = dir.Lstat("."); err != nil {
				return err
			}
		}
		if inodeOf(known) != f.inode || !info.IsDir() || info.Mode()&keptModeBits != f.now {
			return nil
		}
		if f.mark == openedMark {
			if born, err := bornOf(s.project.pathBeside(f.name, base), info); err != nil || born > s.noted {
				return err
			}
		}
		err = dir.Chmod(base, f.final)
		f.changed = err == nil
		return err
	})
	if isGone(err) {
		return nil
	}
	return err
}

const mostErrors = 3

func fewErrors(errs []error) error {
	var few []error
	more := 0
	for _, err := range errs {
		switch {
		case err == nil:
		case len(few) < mostErrors:
			few = append(few, err)
		default:
			more++
		}
	}
	if more > 0 {
		few = append(few, fmt.Errorf("and %d more like these", more))
	}
	return errors.Join(few...)
}
