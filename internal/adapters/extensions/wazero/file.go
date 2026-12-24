package wazero

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"
	"github.com/tetratelabs/wazero/experimental/sysfs"
	"github.com/tetratelabs/wazero/sys"
	"golang.org/x/sys/unix"
)

const openedName = "opened"

type openedFile struct {
	file   *os.File
	hidden *hiddenFolders
	dir    bool
	listed []fs.FileInfo
	loaded bool
	state  *stateFile
}

func wrapOpened(fd int, name string, st unix.Stat_t, hidden *hiddenFolders, state *stateFile) (experimentalsys.File, experimentalsys.Errno) {
	opened := &openedFile{file: os.NewFile(uintptr(fd), name), hidden: hidden, dir: st.Mode&unix.S_IFMT == unix.S_IFDIR, state: state}
	adapted := &sysfs.AdaptFS{FS: oneFile{opened: opened}}
	return adapted.OpenFile(openedName, experimentalsys.O_RDONLY, 0)
}

type oneFile struct {
	opened *openedFile
}

func (o oneFile) Open(name string) (fs.File, error) {
	if name != openedName {
		return nil, fs.ErrNotExist
	}
	if !o.opened.loaded {
		return o.opened, nil
	}
	fd, err := unix.Dup(int(o.opened.file.Fd()))
	if err != nil {
		return nil, err
	}
	if _, err := unix.Seek(fd, 0, io.SeekStart); err != nil {
		return nil, errors.Join(err, unix.Close(fd))
	}
	return &openedFile{file: os.NewFile(uintptr(fd), o.opened.file.Name()), hidden: o.opened.hidden, dir: o.opened.dir, state: o.opened.state}, nil
}

type statInfo struct {
	name string
	st   sys.Stat_t
}

func (s statInfo) Name() string       { return s.name }
func (s statInfo) Size() int64        { return s.st.Size }
func (s statInfo) Mode() fs.FileMode  { return s.st.Mode }
func (s statInfo) ModTime() time.Time { return time.Unix(0, s.st.Mtim) }
func (s statInfo) IsDir() bool        { return s.st.Mode.IsDir() }
func (s statInfo) Sys() any           { return &s.st }

func (f *openedFile) Stat() (fs.FileInfo, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.file.Fd()), &st); err != nil {
		return nil, err
	}
	return statInfo{name: filepath.Base(f.file.Name()), st: statOf(&st)}, nil
}

func (f *openedFile) Read(buf []byte) (int, error) { return f.file.Read(buf) }

func (f *openedFile) ReadAt(buf []byte, off int64) (int, error) { return f.file.ReadAt(buf, off) }

func (f *openedFile) Seek(offset int64, whence int) (int64, error) {
	return f.file.Seek(offset, whence)
}

func (f *openedFile) Write(buf []byte) (int, error) {
	if f.state == nil {
		return f.file.Write(buf)
	}
	return f.state.write(f.file, len(buf), -1, func() (int, error) { return f.file.Write(buf) })
}

func (f *openedFile) WriteAt(buf []byte, off int64) (int, error) {
	if f.state == nil {
		return f.file.WriteAt(buf, off)
	}
	return f.state.write(f.file, len(buf), off, func() (int, error) { return f.file.WriteAt(buf, off) })
}

func (f *openedFile) Close() error { return f.file.Close() }

func (f *openedFile) Readdir(n int) ([]fs.FileInfo, error) {
	if !f.dir {
		return nil, unix.ENOTDIR
	}
	if !f.loaded {
		listed, err := f.list()
		if err != nil {
			return nil, err
		}
		f.listed, f.loaded = listed, true
	}
	if n <= 0 || n > len(f.listed) {
		n = len(f.listed)
	}
	out := f.listed[:n]
	f.listed = f.listed[n:]
	return out, nil
}

func (f *openedFile) list() ([]fs.FileInfo, error) {
	names, err := f.file.Readdirnames(-1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	fd := int(f.file.Fd())
	var out []fs.FileInfo
	for _, name := range names {
		var st unix.Stat_t
		err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if errors.Is(err, unix.ENOENT) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if f.hidden.hides(&st) {
			continue
		}
		out = append(out, statInfo{name: name, st: statOf(&st)})
	}
	return out, nil
}
