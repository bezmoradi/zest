package wazero

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"
	"golang.org/x/sys/unix"
)

const (
	maxFollowedLinks = 40
	walkFlags        = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	thisFolder       = "."
	parentFolder     = ".."
)

type fileID struct {
	dev uint64
	ino uint64
}

func asUint64[N int32 | uint16 | uint32 | uint64](n N) uint64 { return uint64(n) }

func idOf(st *unix.Stat_t) fileID { return fileID{dev: asUint64(st.Dev), ino: st.Ino} }

type grantTop struct {
	path  string
	real  string
	fd    int
	write bool
	own   bool
	state *stateCount
}

type hiddenFolders struct {
	mu  sync.RWMutex
	ids []fileID
}

func (h *hiddenFolders) set(paths []string) error {
	var ids []fileID
	for _, p := range paths {
		var st unix.Stat_t
		err := unix.Stat(p, &st)
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
			continue
		}
		if err != nil {
			return &os.PathError{Op: "stat", Path: p, Err: err}
		}
		ids = append(ids, idOf(&st))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ids = ids
	return nil
}

func (h *hiddenFolders) has(id fileID) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return slices.Contains(h.ids, id)
}

func (h *hiddenFolders) hides(st *unix.Stat_t) bool { return h.has(idOf(st)) }

func (h *hiddenFolders) hidesOpen(fd int) (unix.Stat_t, experimentalsys.Errno) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return st, experimentalsys.UnwrapOSError(err)
	}
	if h.hides(&st) {
		return st, experimentalsys.ENOENT
	}
	hidden, err := hiddenFileSystem(fd)
	if err != nil {
		return st, experimentalsys.UnwrapOSError(err)
	}
	if hidden {
		return st, experimentalsys.ENOENT
	}
	return st, 0
}

type walk struct {
	top    *grantTop
	hidden *hiddenFolders
	fds    []int
	names  []string
	links  int
}

func components(p string) []string {
	return slices.DeleteFunc(strings.Split(p, "/"), func(s string) bool { return s == "" || s == thisFolder })
}

func (w *walk) dir() int { return w.fds[len(w.fds)-1] }

func closeFD(fd int, errno experimentalsys.Errno) experimentalsys.Errno {
	if err := unix.Close(fd); err != nil && errno == 0 {
		return experimentalsys.UnwrapOSError(err)
	}
	return errno
}

func (w *walk) release(errno experimentalsys.Errno) experimentalsys.Errno {
	for _, fd := range w.fds[1:] {
		errno = closeFD(fd, errno)
	}
	w.fds = w.fds[:1]
	return errno
}

func (w *walk) fail(errno experimentalsys.Errno) (*walk, string, experimentalsys.Errno) {
	return nil, "", w.release(errno)
}

func (w *walk) up() experimentalsys.Errno {
	if len(w.fds) == 1 {
		return experimentalsys.EACCES
	}
	errno := closeFD(w.dir(), 0)
	w.fds = w.fds[:len(w.fds)-1]
	w.names = w.names[:len(w.names)-1]
	return errno
}

func (w *walk) reached(name string) string {
	parts := append([]string{w.top.real}, w.names...)
	if name != thisFolder {
		parts = append(parts, name)
	}
	return filepath.Join(parts...)
}

func (w *walk) link(name string) ([]string, bool, experimentalsys.Errno) {
	buf := make([]byte, unix.PathMax)
	n, err := unix.Readlinkat(w.dir(), name, buf)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOENT) {
		return nil, false, 0
	}
	if err != nil {
		return nil, false, experimentalsys.UnwrapOSError(err)
	}
	w.links++
	target := string(buf[:n])
	switch {
	case w.links > maxFollowedLinks:
		return nil, true, experimentalsys.ELOOP
	case path.IsAbs(target):
		return nil, true, experimentalsys.EACCES
	}
	return strings.Split(target, "/"), true, 0
}

func resolve(top *grantTop, hidden *hiddenFolders, rel string, follow bool) (*walk, string, experimentalsys.Errno) {
	w := &walk{top: top, hidden: hidden, fds: []int{top.fd}}
	pending := components(rel)
	for len(pending) > 0 {
		name := pending[0]
		pending = pending[1:]
		switch name {
		case "", thisFolder:
			continue
		case parentFolder:
			if errno := w.up(); errno != 0 {
				return w.fail(errno)
			}
			continue
		}
		if len(pending) == 0 && !follow {
			return w, name, 0
		}
		if len(pending) == 0 {
			target, isLink, errno := w.link(name)
			if errno != 0 {
				return w.fail(errno)
			}
			if isLink {
				pending = target
				continue
			}
			return w, name, 0
		}
		fd, err := unix.Openat(w.dir(), name, walkFlags, 0)
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
			target, isLink, errno := w.link(name)
			if errno != 0 || !isLink {
				if errno == 0 {
					errno = experimentalsys.UnwrapOSError(err)
				}
				return w.fail(errno)
			}
			pending = append(target, pending...)
			continue
		}
		if err != nil {
			return w.fail(experimentalsys.UnwrapOSError(err))
		}
		if _, errno := hidden.hidesOpen(fd); errno != 0 {
			return w.fail(closeFD(fd, errno))
		}
		w.fds = append(w.fds, fd)
		w.names = append(w.names, name)
	}
	return w, thisFolder, 0
}

func (w *walk) lstat(name string) (unix.Stat_t, experimentalsys.Errno) {
	var st unix.Stat_t
	if name == thisFolder {
		if err := unix.Fstat(w.dir(), &st); err != nil {
			return st, experimentalsys.UnwrapOSError(err)
		}
		return st, 0
	}
	if err := unix.Fstatat(w.dir(), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return st, experimentalsys.UnwrapOSError(err)
	}
	if w.hidden.hides(&st) {
		return st, experimentalsys.ENOENT
	}
	return st, 0
}
