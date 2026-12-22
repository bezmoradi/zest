package gitdir

import (
	"crypto/rand"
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

const (
	undoingFile   = "undoing"
	undoingMode   = 0o600
	partPrefix    = ".zest-undo-"
	partNameChars = 8
	undoingHeader = 3
	fileMark      = "f"
	folderMark    = "d"
)

type undoing struct {
	file *os.File
	path string
	tag  string
	at   map[string]int
}

func startUndoing(gitDir, root, kept string, restore []string) (*undoing, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("finding the project folder: %w", err)
	}
	u := &undoing{path: filepath.Join(gitDir, undoingFile), tag: rand.Text()[:partNameChars], at: make(map[string]int, len(restore))}
	if u.file, err = os.OpenFile(u.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, undoingMode); err != nil {
		return nil, fmt.Errorf("recording the undo: %w", err)
	}
	if err := lockFile(u.file, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(fmt.Errorf("holding the record of the undo: %w", err), u.file.Close())
	}
	fields := []string{real, kept, u.tag}
	for i, name := range restore {
		u.at[name] = i
		fields = append(fields, fileMark+name)
	}
	if err := u.write(fields...); err != nil {
		return nil, errors.Join(err, u.file.Close(), os.Remove(u.path))
	}
	return u, nil
}

func (u *undoing) write(fields ...string) error {
	if _, err := io.WriteString(u.file, strings.Join(fields, "\x00")+"\x00"); err != nil {
		return fmt.Errorf("recording the undo: %w", err)
	}
	return nil
}

func (u *undoing) opens(folder string, now, final fs.FileMode) error {
	return u.write(folderMark + strconv.FormatUint(uint64(unixMode(now)), 8) + " " + strconv.FormatUint(uint64(unixMode(final)), 8) + " " + folder)
}

func (u *undoing) part(name string) string {
	return partOf(name, u.tag, u.at[name])
}

func partOf(name, tag string, at int) string {
	return path.Join(path.Dir(name), partPrefix+tag+"-"+strconv.Itoa(at))
}

func (u *undoing) end() error {
	if err := u.file.Close(); err != nil {
		return fmt.Errorf("closing the record of the undo: %w", err)
	}
	return finishStopped(filepath.Dir(u.path), "")
}

func finishStopped(gitDir, onlyRoot string) (err error) {
	record := filepath.Join(gitDir, undoingFile)
	file, err := os.OpenFile(record, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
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
	body, err := io.ReadAll(file)
	if err != nil {
		return fmt.Errorf("reading the record of a stopped undo: %w", err)
	}
	fields := strings.Split(string(body), "\x00")
	fields = fields[:len(fields)-1]
	if len(fields) >= undoingHeader {
		if onlyRoot != "" && fields[0] != onlyRoot {
			return nil
		}
		if err := finishIn(fields[0], fields[1], fields[2], fields[undoingHeader:]); err != nil {
			return fmt.Errorf("clearing what a stopped undo left in %s: %w", fields[0], err)
		}
	}
	if err := errors.Join(removeIfThere(filepath.Join(gitDir, copyingFile)), removeIfThere(record)); err != nil {
		return fmt.Errorf("removing the record of a stopped undo: %w", err)
	}
	return nil
}

func finishIn(root, kept, tag string, entries []string) (err error) {
	project, err := os.OpenRoot(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, project.Close()) }()
	var errs []error
	for i, entry := range entries {
		if name, is := strings.CutPrefix(entry, fileMark); is {
			errs = append(errs, finishFile(project, kept, name, partOf(name, tag, i)))
		}
	}
	for _, entry := range slices.Backward(entries) {
		if folder, is := strings.CutPrefix(entry, folderMark); is {
			errs = append(errs, finishFolder(project, folder))
		}
	}
	return fewErrors(errs)
}

func finishFile(project *os.Root, kept, name, part string) error {
	if _, err := project.Lstat(localPath(part)); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil
	} else if err != nil {
		return err
	}
	_, nowErr := project.Lstat(localPath(name))
	_, keptErr := os.Lstat(filepath.Join(kept, localPath(name)))
	if errors.Is(nowErr, fs.ErrNotExist) && keptErr == nil {
		return project.Rename(localPath(part), localPath(name))
	}
	return project.Remove(localPath(part))
}

func finishFolder(project *os.Root, entry string) error {
	fields := strings.SplitN(entry, " ", 3)
	if len(fields) != 3 {
		return errModesFormat
	}
	now, nowErr := strconv.ParseUint(fields[0], 8, 32)
	final, finalErr := strconv.ParseUint(fields[1], 8, 32)
	if nowErr != nil || finalErr != nil {
		return errModesFormat
	}
	info, err := project.Lstat(localPath(fields[2]))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || err == nil && (!info.IsDir() || info.Mode()&keptModeBits != goMode(uint32(now))) {
		return nil
	}
	if err != nil {
		return err
	}
	return project.Chmod(localPath(fields[2]), goMode(uint32(final)))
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
