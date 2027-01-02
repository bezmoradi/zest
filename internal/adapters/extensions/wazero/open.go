package wazero

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	othersWrite = 0o002
	groupWrite  = 0o020
	rootUID     = 0
)

type moduleFile struct {
	data    []byte
	modTime time.Time
}

func readModule(path string) (_ moduleFile, err error) {
	if !filepath.IsAbs(path) {
		return moduleFile{}, refuse("module %s must be an absolute path", path)
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ELOOP) {
		return moduleFile{}, refuse("module %s is a symbolic link; name the file itself", path)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return moduleFile{}, refuse("module %s doesn't exist", path)
	}
	if err != nil {
		return moduleFile{}, refuse("module %s can't be opened: %v", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("closing %s: %w", path, cerr)
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return moduleFile{}, fmt.Errorf("checking %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return moduleFile{}, refuse("module %s isn't a regular file", path)
	}
	if problem := ownership(info); problem != "" {
		return moduleFile{}, refuse("module %s %s", path, problem)
	}
	folder, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return moduleFile{}, fmt.Errorf("checking the folder of %s: %w", path, err)
	}
	if folder.Mode().Perm()&othersWrite != 0 {
		return moduleFile{}, refuse("module %s is in a folder other users can write to, so they could replace it; move it to a folder of your own", path)
	}
	if groupCanWrite(folder) {
		return moduleFile{}, refuse("module %s is in a folder its group can write to, whose other members could replace it; run chmod g-w on the folder", path)
	}
	if info.Size() > maxModuleBytes {
		return moduleFile{}, refuse("module %s is larger than %d MiB, the most ABI 1 allows", path, maxModuleBytes>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxModuleBytes+1))
	if err != nil {
		return moduleFile{}, fmt.Errorf("reading %s: %w", path, err)
	}
	if len(data) > maxModuleBytes {
		return moduleFile{}, refuse("module %s is larger than %d MiB, the most ABI 1 allows", path, maxModuleBytes>>20)
	}
	return moduleFile{data: data, modTime: info.ModTime()}, nil
}

func ownership(info fs.FileInfo) string {
	if info.Mode().Perm()&othersWrite != 0 {
		return "can be written by other users, so they could replace its code; run chmod o-w on it"
	}
	if groupCanWrite(info) {
		return "can be written by its group, whose other members could replace its code; run chmod g-w on it"
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "has no owner Zest can read"
	}
	if int(st.Uid) != os.Getuid() && st.Uid != rootUID {
		return "belongs to another user"
	}
	return ""
}

func groupCanWrite(info fs.FileInfo) bool {
	if info.Mode().Perm()&groupWrite == 0 {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || st.Gid != st.Uid
}
