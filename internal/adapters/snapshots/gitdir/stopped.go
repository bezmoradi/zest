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
	return place{path: real, inode: inodeOf(info)}, nil
}

type finishing struct {
	here    place
	own     bool
	ended   bool
	settled []int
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
	return fmt.Errorf("a stopped undo left files that Zest can't clear: %s; a file that ends in %s is your version: put its folder back or open it and start Zest again, or rename the file yourself", strings.Join(pathsOf(left), ", "), asideSuffix)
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
		errs = append(errs, holdRecord(path, func(file *os.File) error {
			stuck, err := finishRecord(file, gitDir, f)
			left = append(left, stuck...)
			return err
		}))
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
	path, deleting := file.Name(), f.here.path == ""
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("reading the record of a stopped undo: %w", err)
	}
	header, entries, err := readUndoing(file)
	if errors.Is(err, errUndoingFormat) {
		if f.own || deleting {
			tag := strings.TrimPrefix(filepath.Base(path), undoingPrefix)
			left = append(left, leftover{path: partPrefix + tag + "-*", record: path, tellOnce: true})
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
		root = header.root
	} else if !f.own && f.here.inode != header.rootInode && root != header.root {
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
	s := &stoppedUndo{undoHeader: header, kept: newKeptFolder(gitDir, header.number), project: p, record: file, deleting: deleting, known: f.ended}
	for _, at := range f.settled {
		entries = append(entries, settledMark+strconv.Itoa(at))
	}
	damaged := s.read(entries)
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
	fields := strings.Split(string(body), "\x00")
	fields = fields[:len(fields)-1]
	if len(fields) < recordFields {
		return undoHeader{}, nil, nil
	}
	header, err := parseUndoHeader(fields)
	if err != nil {
		return undoHeader{}, nil, err
	}
	return header, fields[recordFields:], nil
}

func (r *Repo) keptNumber(gitDir, task string) (stopped []string, number int, err error) {
	records, err := undoRecords(gitDir)
	if err != nil {
		return nil, 0, err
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
		number = max(number, header.number)
		if !begun {
			stopped = append(stopped, path)
		}
	}
	next, err := nextKeptNumber(gitDir, last)
	if number == 0 {
		number = next
	}
	return stopped, number, err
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
	kept     *keptFolder
	project  *project
	record   *os.File
	deleting bool
	known    bool
	files    []*recordedFile
	folders  []recordedFolder
	left     []leftover
	pending  bool
}

type recordedFile struct {
	name   string
	at     int
	taken  bool
	folder uint64
	told   bool
	gone   bool
	absent bool
}

type recordedFolder struct {
	mark  string
	name  string
	inode uint64
	now   fs.FileMode
	final fs.FileMode
}

func readFolder(mark, rest string) (recordedFolder, bool) {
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
	f := recordedFolder{mark: mark, name: strings.TrimSuffix(name, "/"), inode: inode, now: goMode(uint32(modes[0])), final: goMode(uint32(modes[1]))}
	return f, found && errors.Join(err, modeErrs[0], modeErrs[1]) == nil
}

func (s *stoppedUndo) read(entries []string) error {
	files := map[int]*recordedFile{}
	damaged := 0
	for i, entry := range entries {
		mark, rest := entry[:min(1, len(entry))], entry[min(1, len(entry)):]
		switch mark {
		case fileMark:
			files[i] = &recordedFile{name: rest, at: i}
		case openedMark, madeMark, emptiedMark:
			f, ok := readFolder(mark, rest)
			if !ok {
				damaged++
				continue
			}
			s.folders = append(s.folders, f)
		case foldersMark:
			s.folders = nil
		case takenMark, settledMark, toldMark:
			if !follow(files, mark, rest) {
				damaged++
			}
		default:
			damaged++
		}
	}
	for _, i := range slices.Sorted(maps.Keys(files)) {
		s.files = append(s.files, files[i])
	}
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
		f.taken = true
		f.folder, err = strconv.ParseUint(folder, 10, 64)
	case settledMark:
		f.taken = false
	case toldMark:
		f.told = true
	}
	return err == nil
}

func (s *stoppedUndo) finish() error {
	root, err := s.project.root.Lstat(".")
	if err != nil {
		return fmt.Errorf("reading the project folder: %w", err)
	}
	s.known = s.known || inodeOf(root) == s.rootInode && s.project.dir == s.root
	emptied, folderErr := s.stillEmptied()
	var errs []error
	for _, f := range s.files {
		errs = append(errs, s.finishFile(f))
	}
	if s.known {
		errs = append(errs, s.placeLoneCopies())
		s.nameGone()
	}
	folderErrs := []error{folderErr}
	for _, folder := range emptied {
		folderErrs = append(folderErrs, s.finishEmptied(folder))
	}
	for _, f := range slices.Backward(s.folders) {
		if f.mark != emptiedMark {
			folderErrs = append(folderErrs, s.finishFolder(f))
		}
	}
	if s.known && len(s.folders) > 0 && errors.Join(folderErrs...) == nil {
		folderErrs = append(folderErrs, appendTo(s.record, foldersMark))
	}
	return fewErrors(slices.Concat(errs, folderErrs))
}

func (s *stoppedUndo) finishFile(f *recordedFile) error {
	part, aside := path.Join(path.Dir(f.name), s.part(f.at)), path.Join(path.Dir(f.name), s.aside(f.at))
	copied, err := isAt(s.kept.copyOf(s.taking(f)))
	if err != nil {
		return err
	}
	f.taken = f.taken || copied
	stuck := path.Dir(f.name) + "/"
	if f.taken {
		stuck = aside
	}
	reached, moved := false, false
	err = s.project.within(f.name, func(dir *os.Root, base string) error {
		old, oldErr := isThere(dir, s.aside(f.at))
		made, madeErr := isThere(dir, s.part(f.at))
		folder, folderErr := dir.Lstat(".")
		if err := errors.Join(oldErr, madeErr, folderErr); err != nil {
			return err
		}
		reached = true
		s.known = s.known || old || made
		if old {
			stuck = aside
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
		moved = !old && f.taken && f.folder != 0 && f.folder != inodeOf(folder)
		f.absent = !old && !moved
		return nil
	})
	if err == nil || !reached && isGone(err) {
		f.gone = f.taken && (err != nil || moved)
		return nil
	}
	s.left = append(s.left, leftover{path: stuck})
	return err
}

func (s *stoppedUndo) taking(f *recordedFile) *takenFile {
	return &takenFile{name: f.name, aside: s.aside(f.at)}
}

func (s *stoppedUndo) finishAside(dir *os.Root, t *takenFile, base string, made bool) error {
	if err := removeIfThere(s.kept.copyOf(t)); err != nil {
		return err
	}
	now, err := isThere(dir, base)
	if err != nil {
		return err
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
	now, err := isThere(dir, base)
	if err != nil {
		return err
	}
	if !now {
		kept, err := s.kept.holds(f.name, func(string, fs.FileInfo) (bool, error) { return true, nil })
		if err != nil {
			return err
		}
		if kept {
			if err := putInto(dir, s.part(f.at), base); !errors.Is(err, fs.ErrExist) {
				return err
			}
		}
	}
	return dir.Remove(s.part(f.at))
}

func (s *stoppedUndo) placeLoneCopies() error {
	var errs []error
	for _, f := range s.files {
		t := s.taking(f)
		copied, err := isAt(s.kept.copyOf(t))
		if err == nil && copied && f.absent {
			err = s.kept.moveTo(t, s.kept.copyOf(t))
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *stoppedUndo) nameGone() {
	for _, f := range s.files {
		if !f.gone {
			continue
		}
		s.pending = true
		if !f.told {
			s.left = append(s.left, leftover{path: path.Join(path.Dir(f.name), s.aside(f.at)), record: s.record.Name(), tellOnce: true, told: toldMark + strconv.Itoa(f.at)})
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

func (s *stoppedUndo) stillEmptied() ([]string, error) {
	record, err := s.record.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading the time of a stopped undo's record: %w", err)
	}
	var emptied []string
	var errs []error
	for _, f := range s.folders {
		if f.mark != emptiedMark {
			continue
		}
		err := s.project.within(f.name, func(dir *os.Root, base string) error {
			info, err := dir.Lstat(base)
			if err == nil && info.IsDir() && inodeOf(info) == f.inode && !info.ModTime().After(record.ModTime()) {
				emptied = append(emptied, f.name)
			}
			return err
		})
		if err != nil && !isGone(err) && !errors.Is(err, fs.ErrPermission) {
			errs = append(errs, err)
		}
	}
	return emptied, errors.Join(errs...)
}

func (s *stoppedUndo) finishEmptied(folder string) error {
	err := s.project.removeFolder(folder)
	if isGone(err) || isFilled(err) || errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

func (s *stoppedUndo) finishFolder(f recordedFolder) error {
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
		return dir.Chmod(base, f.final)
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
