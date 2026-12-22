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
	"strconv"
	"strings"
	"syscall"
)

const (
	undoingPrefix = "undoing-"
	undoingMode   = 0o600
	partPrefix    = ".zest-undo-"
	asideSuffix   = "-old"
	tagChars      = 8
	fileMark      = "f"
	copiedMark    = "c"
	againMark     = "a"
	openedMark    = "o"
	madeMark      = "m"
	emptiedMark   = "e"
	recordFields  = 5
)

type undoHeader struct {
	root      string
	rootInode uint64
	number    int
	task      string
	tag       string
}

func (h undoHeader) fields() []string {
	return []string{h.root, strconv.FormatUint(h.rootInode, 10), strconv.Itoa(h.number), h.task, h.tag}
}

func parseUndoHeader(fields []string) (undoHeader, error) {
	inode, inodeErr := strconv.ParseUint(fields[1], 10, 64)
	number, numberErr := strconv.Atoi(fields[2])
	if inodeErr != nil || numberErr != nil {
		return undoHeader{}, errUndoingFormat
	}
	return undoHeader{root: fields[0], rootInode: inode, number: number, task: fields[3], tag: fields[4]}, nil
}

func record(fields ...string) string {
	return strings.Join(fields, "\x00") + "\x00"
}

type undoing struct {
	undoHeader
	project *project
	file    *os.File
	at      map[string]int
}

func startUndoing(gitDir string, p *project, number int, task string, files []string) (*undoing, error) {
	here, err := placeOf(p.dir)
	if err != nil {
		return nil, err
	}
	u := &undoing{project: p, at: make(map[string]int, len(files)), root: here.path, rootInode: here.inode, number: number, task: task}
	for held := false; !held; {
		u.tag = rand.Text()[:tagChars]
		if u.file, held, err = holdNewFile(filepath.Join(gitDir, undoingPrefix+u.tag)); err != nil {
			return nil, fmt.Errorf("recording the undo: %w", err)
		}
	}
	fields := u.fields()
	for i, name := range files {
		u.at[name] = i
		fields = append(fields, fileMark+name)
	}
	if err := u.write(fields...); err != nil {
		return nil, errors.Join(err, u.file.Close(), os.Remove(u.file.Name()))
	}
	return u, nil
}

func holdNewFile(path string) (*os.File, bool, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, undoingMode)
	if err != nil {
		return nil, false, err
	}
	if err := lockFile(file, syscall.LOCK_EX); err != nil {
		return nil, false, errors.Join(err, file.Close())
	}
	there, err := stillNamed(file)
	if err != nil || !there {
		return nil, false, errors.Join(err, file.Close())
	}
	return file, true, nil
}

func stillNamed(file *os.File) (bool, error) {
	opened, err := file.Stat()
	if err != nil {
		return false, err
	}
	named, err := os.Lstat(file.Name())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && os.SameFile(opened, named), err
}

func (u *undoing) write(fields ...string) error {
	if _, err := io.WriteString(u.file, record(fields...)); err != nil {
		return fmt.Errorf("recording the undo: %w", err)
	}
	return nil
}

func (u *undoing) opens(folder string, now, final fs.FileMode) error {
	return u.changesMode(openedMark, folder, folder, now, final)
}

func (u *undoing) makes(folder string, final fs.FileMode) error {
	return u.changesMode(madeMark, folder, path.Dir(strings.TrimSuffix(folder, "/")), privateFolder, final)
}

func (u *undoing) changesMode(mark, folder, known string, now, final fs.FileMode) error {
	info, err := u.project.root.Lstat(localPath(known))
	if err != nil {
		return fmt.Errorf("recording the undo: %w", err)
	}
	return u.write(mark + strings.Join([]string{octal(now), octal(final), strconv.FormatUint(inodeOf(info), 10), folder}, " "))
}

func (u *undoing) empties(folders []string) error {
	fields := make([]string, 0, len(folders))
	for _, folder := range folders {
		fields = append(fields, emptiedMark+folder)
	}
	if len(fields) == 0 {
		return nil
	}
	return u.write(fields...)
}

func octal(mode fs.FileMode) string {
	return strconv.FormatUint(uint64(unixMode(mode)), 8)
}

func inodeOf(info fs.FileInfo) uint64 {
	id, _ := identify(info)
	return id.inode
}

func (u *undoing) copied(names []string) error {
	fields := make([]string, 0, len(names))
	for _, name := range names {
		fields = append(fields, copiedMark+strconv.Itoa(u.at[name]))
	}
	return u.write(fields...)
}

func (u *undoing) taking(name string) takenFile {
	return takenFile{name: name, aside: u.aside(u.at[name])}
}

func (u *undoing) again(name string) error {
	return u.write(againMark + strconv.Itoa(u.at[name]))
}

func (h undoHeader) part(at int) string {
	return partPrefix + h.tag + "-" + strconv.Itoa(at)
}

func (h undoHeader) aside(at int) string {
	return h.part(at) + asideSuffix
}

func (u *undoing) end(gitDir string) ([]string, error) {
	if err := u.file.Close(); err != nil {
		return nil, fmt.Errorf("closing the record of the undo: %w", err)
	}
	here, err := placeOf(u.project.dir)
	if err != nil {
		return nil, err
	}
	return finishUndoing(u.file.Name(), gitDir, finishing{here: here, own: true, ended: true})
}
