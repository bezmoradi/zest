package gitdir

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	here  place
	own   bool
	ended bool
}

func undoRecords(gitDir string) ([]string, error) {
	return filesIn(gitDir, func(name string) bool { return strings.HasPrefix(name, undoingPrefix) })
}

func finishStopped(gitDir string, f finishing) (left []string, err error) {
	records, err := undoRecords(gitDir)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, path := range records {
		stuck, err := finishUndoing(path, gitDir, f)
		left, errs = append(left, stuck...), append(errs, err)
	}
	return left, errors.Join(errs...)
}

func finishUndoing(path, gitDir string, f finishing) (left []string, err error) {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("opening the record of a stopped undo: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := lockFile(file, syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("holding the record of a stopped undo: %w", err)
	}
	header, entries, err := readUndoing(file)
	if errors.Is(err, errUndoingFormat) {
		return nil, errors.Join(err, removeRecord(path))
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
	s := &stoppedUndo{undoHeader: header, kept: newKeptFolder(gitDir, header.number)}
	root := f.here.path
	same := f.here.inode == header.rootInode
	if root == "" {
		root = header.root
	} else if !f.own && !same && root != header.root {
		return nil, nil
	}
	left, err = s.finish(root, entries)
	if f.here.path == "" && errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("a stopped undo worked in %s, which is gone; if you moved it, a file named %s… may still be in it", root, partPrefix+header.tag)
	}
	if err != nil {
		return left, fmt.Errorf("clearing what a stopped undo left in %s: %w", root, err)
	}
	settled := same && root == header.root || s.found || f.ended
	if !settled {
		return nil, nil
	}
	count, err := s.kept.count()
	if err != nil {
		return nil, err
	}
	if count == 0 {
		if err := os.RemoveAll(s.kept.path); err != nil {
			return nil, fmt.Errorf("removing the folder a stopped undo kept nothing in: %w", err)
		}
	} else if !f.ended {
		if err := file.Truncate(int64(len(record(header.fields()...)))); err != nil {
			return nil, fmt.Errorf("shortening the record of a stopped undo: %w", err)
		}
		return nil, nil
	}
	return nil, removeRecord(path)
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

func stoppedFor(gitDir, task string) (records []string, number int, err error) {
	all, err := undoRecords(gitDir)
	if err != nil {
		return nil, 0, err
	}
	for _, path := range all {
		file, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, 0, fmt.Errorf("opening the record of a stopped undo: %w", err)
		}
		header, entries, err := readUndoing(file)
		if err := errors.Join(err, file.Close()); err != nil && !errors.Is(err, errUndoingFormat) {
			return nil, 0, err
		}
		if header.task != task {
			continue
		}
		number = max(number, header.number)
		if len(entries) == 0 {
			records = append(records, path)
		}
	}
	return records, number, nil
}

type stoppedUndo struct {
	undoHeader
	kept    *keptFolder
	project *project
	copied  map[int]bool
	found   bool
}

func (s *stoppedUndo) finish(root string, entries []string) (left []string, err error) {
	if s.project, err = openProject(root, false); err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, s.project.close()) }()
	s.copied = map[int]bool{}
	for _, entry := range entries {
		mark, at := entry[:min(1, len(entry))], entry[min(1, len(entry)):]
		if mark != copiedMark && mark != againMark {
			continue
		}
		n, err := strconv.Atoi(at)
		if err != nil {
			return nil, errUndoingFormat
		}
		s.copied[n] = mark == copiedMark
	}
	var errs []error
	for i, entry := range entries {
		if name, is := strings.CutPrefix(entry, fileMark); is {
			stuck, err := s.finishFile(name, i)
			left, errs = append(left, stuck...), append(errs, err)
		}
	}
	for _, entry := range entries {
		if folder, is := strings.CutPrefix(entry, emptiedMark); is {
			errs = append(errs, s.finishEmptied(folder))
		}
	}
	for _, entry := range slices.Backward(entries) {
		if folder, is := strings.CutPrefix(entry, openedMark); is {
			errs = append(errs, s.finishFolder(folder, false))
		} else if folder, is := strings.CutPrefix(entry, madeMark); is {
			errs = append(errs, s.finishFolder(folder, true))
		}
	}
	return left, fewErrors(errs)
}

func (s *stoppedUndo) finishFile(name string, at int) (left []string, err error) {
	part, aside := s.part(at), s.aside(at)
	if err := s.finishCopy(&takenFile{name: name, aside: aside}, s.copied[at]); err != nil {
		return nil, err
	}
	err = s.project.within(name, func(dir *os.Root, base string) error {
		old, oldErr := isThere(dir, aside)
		made, madeErr := isThere(dir, part)
		now, nowErr := isThere(dir, base)
		if err := errors.Join(oldErr, madeErr, nowErr); err != nil {
			left = append(left, path.Join(path.Dir(name), part))
			return err
		}
		s.found = s.found || old || made
		if old {
			if err := s.finishAside(dir, name, base, aside, now, s.copied[at]); err != nil {
				left = append(left, path.Join(path.Dir(name), aside))
				return err
			}
			now = now || !s.copied[at]
		}
		if !made {
			return nil
		}
		if err := s.finishPart(dir, name, base, part, now); err != nil {
			left = append(left, path.Join(path.Dir(name), part))
			return err
		}
		return nil
	})
	if isGone(err) {
		return nil, nil
	}
	return left, err
}

func (s *stoppedUndo) finishCopy(t *takenFile, whole bool) error {
	if !whole {
		return removeIfThere(s.kept.copyOf(t))
	}
	if _, err := os.Lstat(s.kept.copyOf(t)); err != nil {
		if isGone(err) {
			return nil
		}
		return err
	}
	return s.kept.moveTo(t, s.kept.copyOf(t))
}

func (s *stoppedUndo) finishAside(dir *os.Root, name, base, aside string, now, copied bool) error {
	if copied {
		return dir.Remove(aside)
	}
	if !now {
		if err := putInto(dir, aside, base); !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	t := &takenFile{name: name, aside: aside}
	if err := s.kept.move(s.project, dir, t); err != nil {
		return err
	}
	if err := errors.Join(s.kept.flush([]*takenFile{t}), s.kept.placeCopies([]*takenFile{t})); err != nil {
		return err
	}
	return t.drop(dir)
}

func (s *stoppedUndo) finishPart(dir *os.Root, name, base, part string, now bool) error {
	if !now {
		_, err := os.Lstat(filepath.Join(s.kept.path, localPath(name)))
		if err != nil && !isGone(err) {
			return err
		}
		if err == nil {
			if err := putInto(dir, part, base); !errors.Is(err, fs.ErrExist) {
				return err
			}
		}
	}
	return dir.Remove(part)
}

func isThere(dir *os.Root, name string) (bool, error) {
	_, err := dir.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *stoppedUndo) finishEmptied(folder string) error {
	err := s.project.within(folder, func(dir *os.Root, base string) error {
		if info, err := dir.Lstat(base); err != nil || !info.IsDir() {
			return err
		}
		return dir.Remove(base)
	})
	if isGone(err) || errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) || errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

func (s *stoppedUndo) finishFolder(entry string, made bool) error {
	fields := strings.SplitN(entry, " ", 4)
	if len(fields) != 4 {
		return errUndoingFormat
	}
	now, nowErr := strconv.ParseUint(fields[0], 8, 32)
	final, finalErr := strconv.ParseUint(fields[1], 8, 32)
	inode, inodeErr := strconv.ParseUint(fields[2], 10, 64)
	if nowErr != nil || finalErr != nil || inodeErr != nil {
		return errUndoingFormat
	}
	err := s.project.within(strings.TrimSuffix(fields[3], "/"), func(dir *os.Root, base string) error {
		info, err := dir.Lstat(base)
		if err != nil {
			return err
		}
		known := info
		if made {
			if known, err = dir.Lstat("."); err != nil {
				return err
			}
		}
		if inodeOf(known) != inode || !info.IsDir() || info.Mode()&keptModeBits != goMode(uint32(now)) {
			return nil
		}
		return dir.Chmod(base, goMode(uint32(final)))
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
