package gitdir

import (
	"crypto/rand"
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
	"sync"
	"syscall"
)

const (
	undoingPrefix  = "undoing-"
	undoingMode    = 0o600
	partPrefix     = ".zest-undo-"
	asideSuffix    = "-old"
	tagChars       = 8
	fileMark       = "f"
	takenMark      = "t"
	settledMark    = "d"
	partMark       = "p"
	partGoneMark   = "c"
	toldMark       = "n"
	damageToldMark = toldMark + "*"
	openedMark     = "o"
	madeMark       = "m"
	emptiedMark    = "e"
	foldersMark    = "s"
	recordFields   = 6
	noMark         = "0"
)

type undoHeader struct {
	root   place
	number int
	task   string
	tag    string
}

func (h undoHeader) fields() []string {
	return []string{h.root.path, strconv.FormatUint(h.root.inode, 10), h.root.mark, strconv.Itoa(h.number), h.task, h.tag}
}

func parseUndoHeader(fields []string) (undoHeader, error) {
	inode, inodeErr := strconv.ParseUint(fields[1], 10, 64)
	number, numberErr := strconv.Atoi(fields[3])
	if inodeErr != nil || numberErr != nil {
		return undoHeader{}, errUndoingFormat
	}
	return undoHeader{root: place{path: fields[0], inode: inode, mark: fields[2]}, number: number, task: fields[4], tag: fields[5]}, nil
}

func record(fields ...string) string {
	return strings.Join(fields, "\x00") + "\x00"
}

type undoing struct {
	undoHeader
	project *project
	file    *os.File
	at      map[string]int
	diskErr error

	mu       sync.Mutex
	touched  map[string]bool
	unnoted  []string
	markErrs []error
}

func startUndoing(gitDir string, p *project, number int, task string, files []string) (*undoing, error) {
	here, err := placeOf(p.dir)
	if err != nil {
		return nil, err
	}
	u := &undoing{project: p, at: make(map[string]int, len(files)), touched: map[string]bool{}, root: here, number: number, task: task}
	for held := false; !held; {
		u.tag = rand.Text()[:tagChars]
		if u.file, held, err = holdNewFile(filepath.Join(gitDir, undoingPrefix+u.tag)); err != nil {
			return nil, fmt.Errorf("recording the undo: %w", cause(err))
		}
	}
	fields := u.fields()
	for i, name := range files {
		u.at[name] = i
		fields = append(fields, fileMark+name)
	}
	if err := errors.Join(u.write(fields...), withFile(gitDir, folderToDisk), u.file.Sync()); err != nil {
		return nil, errors.Join(fmt.Errorf("recording the undo: %w", cause(err)), u.file.Close(), os.Remove(u.file.Name()))
	}
	return u, nil
}

func holdNewFile(path string) (*os.File, bool, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_APPEND, undoingMode)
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
	u.mu.Lock()
	defer u.mu.Unlock()
	return appendTo(u.file, fields...)
}

func appendTo(file *os.File, fields ...string) error {
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("reading the size of an undo's record: %w", cause(err))
	}
	end, err := endOfNotes(file, info.Size())
	if err != nil {
		return fmt.Errorf("reading the end of an undo's record: %w", cause(err))
	}
	if end < info.Size() {
		if err := file.Truncate(end); err != nil {
			return fmt.Errorf("cutting an unfinished note off an undo's record: %w", cause(err))
		}
	}
	if _, err := io.WriteString(file, record(fields...)); err != nil {
		return errors.Join(fmt.Errorf("writing an undo's record: %w", cause(err)), file.Truncate(end))
	}
	return nil
}

func endOfNotes(file io.ReaderAt, size int64) (int64, error) {
	last := make([]byte, 1)
	for end := size; end > 0; end-- {
		if _, err := file.ReadAt(last, end-1); err != nil {
			return 0, err
		}
		if last[0] == 0 {
			return end, nil
		}
	}
	return 0, nil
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
		return fmt.Errorf("recording the undo: %w", cause(err))
	}
	return u.write(mark + strings.Join([]string{octal(now), octal(final), strconv.FormatUint(inodeOf(info), 10), folder}, " "))
}

func (u *undoing) empties(folders []string) error {
	fields := make([]string, 0, len(folders))
	for _, folder := range folders {
		info, err := u.project.root.Lstat(localPath(folder))
		if isGone(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("recording the undo: %w", cause(err))
		}
		fields = append(fields, emptiedMark+strconv.FormatUint(inodeOf(info), 10)+" "+folder)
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

func isFolderOf(dir *os.Root, inode uint64) (bool, error) {
	info, err := dir.Lstat(".")
	return err == nil && inodeOf(info) == inode, err
}

func (u *undoing) taking(name string) *takenFile {
	return &takenFile{name: name, aside: u.aside(u.at[name]), record: u}
}

func (u *undoing) touches(name string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.touched[name] = true
}

func (u *undoing) takes(files []*takenFile) error {
	var fields []string
	var noted []*takenFile
	for _, t := range files {
		folder, err := u.project.root.Lstat(localPath(path.Dir(t.name)))
		if err != nil {
			continue
		}
		u.touches(t.name)
		t.folder = inodeOf(folder)
		noted = append(noted, t)
		fields = append(fields, u.inFolder(takenMark, t.name, folder))
	}
	if len(fields) == 0 {
		return nil
	}
	if err := errors.Join(u.write(fields...), handToDisk(u.file)); err != nil {
		return err
	}
	for _, t := range noted {
		t.noted = true
	}
	return nil
}

func (u *undoing) handToDisk() error {
	if err := u.project.handFoldersToDisk(slices.Collect(maps.Keys(u.touched))); err != nil {
		u.diskErr = fmt.Errorf("handing the folders the undo wrote in to the disk: %w", cause(err))
	}
	return u.diskErr
}

func (u *undoing) settles(name string) {
	u.closes(settledMark, name)
}

func (u *undoing) clearsPart(name string) {
	u.closes(partGoneMark, name)
}

func (u *undoing) closes(mark, name string) {
	note := mark + strconv.Itoa(u.at[name])
	if err := u.write(note); err != nil {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.unnoted, u.markErrs = append(u.unnoted, note), append(u.markErrs, err)
	}
}

func (u *undoing) preparesParts(files []*putBack) error {
	var fields []string
	for _, f := range files {
		if f.err != nil {
			continue
		}
		if folder, err := u.project.root.Lstat(localPath(path.Dir(f.name))); err == nil {
			f.folder = inodeOf(folder)
			fields = append(fields, u.inFolder(partMark, f.name, folder))
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return u.write(fields...)
}

func (u *undoing) inFolder(mark, name string, folder fs.FileInfo) string {
	return mark + strconv.Itoa(u.at[name]) + " " + strconv.FormatUint(inodeOf(folder), 10)
}

func (h undoHeader) part(at int) string {
	return partPrefix + h.tag + "-" + strconv.Itoa(at)
}

func (h undoHeader) aside(at int) string {
	return h.part(at) + asideSuffix
}

func (u *undoing) end(gitDir string) ([]leftover, error) {
	if u.diskErr != nil {
		return nil, u.file.Close()
	}
	here, err := placeOf(u.project.dir)
	if err != nil {
		return nil, errors.Join(err, u.file.Close())
	}
	left, err := finishRecord(u.file, gitDir, finishing{here: here, own: true, ended: true, unnoted: u.unnoted, touched: u.touched})
	if len(left) > 0 {
		err = errors.Join(err, fewErrors(u.markErrs))
	}
	return left, errors.Join(err, u.file.Close())
}
