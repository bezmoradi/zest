package wazero

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"
	"github.com/tetratelabs/wazero/sys"
	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	changeCreate       = "create"
	changeWrite        = "write"
	changeDelete       = "delete"
	changeMakeFolder   = "make a folder"
	changeRemoveFolder = "remove a folder"
	writeFlags         = experimentalsys.O_RDWR | experimentalsys.O_WRONLY | experimentalsys.O_APPEND | experimentalsys.O_CREAT | experimentalsys.O_TRUNC
)

type grantFS struct {
	experimentalsys.UnimplementedFS
	top      *grantTop
	hidden   *hiddenFolders
	door     *doorCall
	readOnly bool
	frozen   []string
	renaming func(dir int, name string) func() (int64, error)
}

var _ experimentalsys.FS = (*grantFS)(nil)

func (g *grantFS) requested(rel string) string {
	return filepath.Join(g.top.path, filepath.FromSlash(rel))
}

func (g *grantFS) writable(paths ...string) experimentalsys.Errno {
	if g.readOnly {
		return experimentalsys.EROFS
	}
	for _, p := range paths {
		if slices.ContainsFunc(g.frozen, func(f string) bool { return inside(f, p) }) {
			return experimentalsys.EROFS
		}
	}
	return 0
}

func inside(folder, p string) bool {
	rel, err := filepath.Rel(folder, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func (g *grantFS) note(write bool, change, p string) {
	if !g.top.own {
		g.door.files.note(write, change, p)
	}
}

func (g *grantFS) noteRename(from, to string) {
	if !g.top.own {
		g.door.files.noteRename(from, to)
	}
}

func (g *grantFS) ask(w *walk, write bool, change, requested, reached string) experimentalsys.Errno {
	if g.top.own {
		return 0
	}
	if g.door == nil || g.door.keeper == nil {
		return experimentalsys.EACCES
	}
	f := domain.DoorFile{Entry: g.door.ext.Name, Write: write, Change: change, Path: requested, Reached: reached, RealRoot: g.door.realRoot}
	if write {
		dirs, err := w.gitDirs(g.door.realRoot)
		if err != nil {
			return g.door.fail(fmt.Errorf("looking for git folders around %s: %w", requested, err))
		}
		f.GitDirs = dirs
	}
	return g.door.fileAnswer(f)
}

func canWrite(w *walk, name string) experimentalsys.Errno {
	return experimentalsys.UnwrapOSError(unix.Faccessat(w.dir(), name, unix.W_OK, unix.AT_EACCESS))
}

func (g *grantFS) OpenFile(rel string, flag experimentalsys.Oflag, perm fs.FileMode) (file experimentalsys.File, errno experimentalsys.Errno) {
	write := flag&writeFlags != 0
	if write && g.readOnly {
		return nil, experimentalsys.EROFS
	}
	w, name, errno := resolve(g.top, g.hidden, rel, flag&experimentalsys.O_NOFOLLOW == 0)
	if errno != 0 {
		return nil, errno
	}
	defer func() {
		if errno = w.release(errno); errno != 0 && file != nil {
			errno = firstErrno(errno, file.Close())
			file = nil
		}
	}()
	requested, reached := g.requested(rel), w.reached(name)
	change := changeWrite
	if write {
		if errno := g.writable(requested, reached); errno != 0 {
			return nil, errno
		}
		st, errno := w.lstat(name)
		switch {
		case errno == experimentalsys.ENOENT && flag&experimentalsys.O_CREAT != 0 && !g.hidden.hides(&st):
			change = changeCreate
			errno = canWrite(w, thisFolder)
		case errno == 0 && st.Mode&unix.S_IFMT == unix.S_IFREG:
			errno = canWrite(w, name)
		}
		if errno != 0 {
			return nil, errno
		}
	}
	if errno := g.ask(w, write, change, requested, reached); errno != 0 {
		return nil, errno
	}
	fd := -1
	var st unix.Stat_t
	open := func() error {
		opened, err := unix.Openat(w.dir(), name, openFlags(flag, change), uint32(perm.Perm()))
		if err != nil {
			return err
		}
		fd = opened
		st, errno = g.hidden.hidesOpen(fd)
		if errno == 0 {
			errno = openable(&st)
		}
		if errno == 0 {
			errno = experimentalsys.UnwrapOSError(blocking(fd))
		}
		if errno == 0 && flag&experimentalsys.O_TRUNC != 0 && st.Mode&unix.S_IFMT == unix.S_IFREG {
			errno = experimentalsys.UnwrapOSError(unix.Ftruncate(fd, 0))
		}
		return nil
	}
	var grow int64
	if change == changeCreate && write {
		grow = stateEntryBytes
	}
	if err := g.counted(grow, func() (int64, error) { return fileCost(w.dir(), name) }, open); err != nil {
		errno = experimentalsys.UnwrapOSError(err)
		if fd < 0 {
			return nil, errno
		}
	}
	if errno == 0 {
		file, errno = wrapOpened(fd, reached, st, g.hidden, g.stateFile(flag))
	}
	if errno != 0 {
		return nil, closeFD(fd, errno)
	}
	if write || st.Mode&unix.S_IFMT == unix.S_IFREG {
		g.note(write, change, reached)
	}
	return file, 0
}

func (g *grantFS) stateFile(flag experimentalsys.Oflag) *stateFile {
	if g.top.state == nil || flag&writeFlags == 0 {
		return nil
	}
	return &stateFile{count: g.top.state, door: g.door, append: flag&experimentalsys.O_APPEND != 0}
}

func (g *grantFS) counted(grow int64, cost func() (int64, error), do func() error) error {
	if g.top.state == nil {
		return do()
	}
	var before int64
	err := g.top.state.update(g.door.ctx, func() (int64, error) {
		var err error
		before, err = cost()
		return grow, err
	}, func() (int64, error) {
		derr := do()
		after, err := cost()
		return after - before, firstError(derr, err)
	})
	if errors.Is(err, errStateFull) {
		g.door.storageFull()
		return unix.EIO
	}
	return err
}

func firstErrno(a, b experimentalsys.Errno) experimentalsys.Errno {
	if a != 0 {
		return a
	}
	return b
}

func blocking(fd int) error {
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return err
	}
	_, err = unix.FcntlInt(uintptr(fd), unix.F_SETFL, flags&^unix.O_NONBLOCK)
	return err
}

func openable(st *unix.Stat_t) experimentalsys.Errno {
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		return 0
	case unix.S_IFREG:
		if st.Nlink > 1 {
			return experimentalsys.EACCES
		}
		return 0
	}
	return experimentalsys.EACCES
}

func openFlags(flag experimentalsys.Oflag, change string) int {
	out := unixFlags(flag) | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	if change == changeCreate {
		out |= unix.O_EXCL
	}
	return out
}

func unixFlags(flag experimentalsys.Oflag) int {
	var out int
	switch {
	case flag&experimentalsys.O_RDWR != 0:
		out = unix.O_RDWR
	case flag&experimentalsys.O_WRONLY != 0:
		out = unix.O_WRONLY
	default:
		out = unix.O_RDONLY
	}
	pairs := []struct {
		from experimentalsys.Oflag
		to   int
	}{
		{experimentalsys.O_APPEND, unix.O_APPEND}, {experimentalsys.O_CREAT, unix.O_CREAT}, {experimentalsys.O_DIRECTORY, unix.O_DIRECTORY},
		{experimentalsys.O_DSYNC, unix.O_DSYNC}, {experimentalsys.O_EXCL, unix.O_EXCL}, {experimentalsys.O_SYNC, unix.O_SYNC},
	}
	for _, p := range pairs {
		if flag&p.from != 0 {
			out |= p.to
		}
	}
	return out
}

func (g *grantFS) Lstat(rel string) (sys.Stat_t, experimentalsys.Errno) { return g.stat(rel, false) }

func (g *grantFS) Stat(rel string) (sys.Stat_t, experimentalsys.Errno) { return g.stat(rel, true) }

func (g *grantFS) stat(rel string, follow bool) (_ sys.Stat_t, errno experimentalsys.Errno) {
	w, name, errno := resolve(g.top, g.hidden, rel, follow)
	if errno != 0 {
		return sys.Stat_t{}, errno
	}
	defer func() { errno = w.release(errno) }()
	st, errno := w.lstat(name)
	if errno != 0 {
		return sys.Stat_t{}, errno
	}
	return statOf(&st), 0
}

func (g *grantFS) Readlink(rel string) (_ string, errno experimentalsys.Errno) {
	w, name, errno := resolve(g.top, g.hidden, rel, false)
	if errno != 0 {
		return "", errno
	}
	defer func() { errno = w.release(errno) }()
	if _, errno := w.lstat(name); errno != 0 {
		return "", errno
	}
	buf := make([]byte, unix.PathMax)
	n, err := unix.Readlinkat(w.dir(), name, buf)
	if err != nil {
		return "", experimentalsys.UnwrapOSError(err)
	}
	return string(buf[:n]), 0
}

func (g *grantFS) change(rel, change string, mustExist bool, do func(dir int, name string) error) (_ string, errno experimentalsys.Errno) {
	if g.readOnly {
		return "", experimentalsys.EROFS
	}
	w, name, errno := resolve(g.top, g.hidden, rel, false)
	if errno != 0 {
		return "", errno
	}
	defer func() { errno = w.release(errno) }()
	if name == thisFolder {
		return "", experimentalsys.EINVAL
	}
	requested, reached := g.requested(rel), w.reached(name)
	if errno := g.writable(requested, reached); errno != 0 {
		return "", errno
	}
	st, errno := w.lstat(name)
	if errno != 0 && (mustExist || errno != experimentalsys.ENOENT || g.hidden.hides(&st)) {
		return "", errno
	}
	if errno := canWrite(w, thisFolder); errno != 0 {
		return "", errno
	}
	if errno := g.ask(w, true, change, requested, reached); errno != 0 {
		return "", errno
	}
	var grow int64
	if !mustExist && g.renaming == nil {
		grow = stateEntryBytes
	}
	cost := func() (int64, error) { return fileCost(w.dir(), name) }
	if g.renaming != nil {
		cost = g.renaming(w.dir(), name)
	}
	if err := g.counted(grow, cost, func() error { return do(w.dir(), name) }); err != nil {
		return "", experimentalsys.UnwrapOSError(err)
	}
	return reached, 0
}

func (g *grantFS) Mkdir(rel string, perm fs.FileMode) experimentalsys.Errno {
	reached, errno := g.change(rel, changeMakeFolder, false, func(dir int, name string) error {
		return unix.Mkdirat(dir, name, uint32(perm.Perm()))
	})
	if errno == 0 {
		g.note(true, changeCreate, reached)
	}
	return errno
}

func (g *grantFS) Rmdir(rel string) experimentalsys.Errno {
	reached, errno := g.change(rel, changeRemoveFolder, true, func(dir int, name string) error {
		return unix.Unlinkat(dir, name, unix.AT_REMOVEDIR)
	})
	if errno == 0 {
		g.note(true, changeDelete, reached)
	}
	return errno
}

func (g *grantFS) Unlink(rel string) experimentalsys.Errno {
	reached, errno := g.change(rel, changeDelete, true, func(dir int, name string) error {
		return unix.Unlinkat(dir, name, 0)
	})
	if errno == 0 {
		g.note(true, changeDelete, reached)
	}
	return errno
}

func (g *grantFS) Symlink(target, rel string) experimentalsys.Errno {
	reached, errno := g.change(rel, "create a link to "+target, false, func(dir int, name string) error {
		return unix.Symlinkat(target, dir, name)
	})
	if errno == 0 {
		g.note(true, changeCreate, reached)
	}
	return errno
}

func (g *grantFS) Link(string, string) experimentalsys.Errno { return experimentalsys.EPERM }

func (g *grantFS) Chmod(string, fs.FileMode) experimentalsys.Errno { return experimentalsys.ENOSYS }

func (g *grantFS) Rename(from, to string) (errno experimentalsys.Errno) {
	if g.readOnly {
		return experimentalsys.EROFS
	}
	src, srcName, errno := resolve(g.top, g.hidden, from, false)
	if errno != 0 {
		return errno
	}
	defer func() { errno = src.release(errno) }()
	reachedFrom := src.reached(srcName)
	if _, errno := src.lstat(srcName); errno != 0 {
		return errno
	}
	if errno := g.writable(g.requested(from), reachedFrom); errno != 0 {
		return errno
	}
	if errno := canWrite(src, thisFolder); errno != 0 {
		return errno
	}
	if errno := g.ask(src, true, "rename to "+g.requested(to), g.requested(from), reachedFrom); errno != 0 {
		return errno
	}
	g.renaming = func(dir int, name string) func() (int64, error) {
		return func() (int64, error) {
			from, err := fileCost(src.dir(), srcName)
			if err != nil {
				return 0, err
			}
			to, err := fileCost(dir, name)
			return from + to, err
		}
	}
	defer func() { g.renaming = nil }()
	reachedTo, errno := g.change(to, "replace with "+g.requested(from), false, func(dir int, name string) error {
		return unix.Renameat(src.dir(), srcName, dir, name)
	})
	if errno != 0 {
		return errno
	}
	g.noteRename(reachedFrom, reachedTo)
	return 0
}

func (g *grantFS) Utimens(rel string, atim, mtim int64) (errno experimentalsys.Errno) {
	if g.readOnly {
		return experimentalsys.EROFS
	}
	w, name, errno := resolve(g.top, g.hidden, rel, true)
	if errno != 0 {
		return errno
	}
	defer func() { errno = w.release(errno) }()
	if _, errno := w.lstat(name); errno != 0 {
		return errno
	}
	if errno := g.writable(g.requested(rel), w.reached(name)); errno != 0 {
		return errno
	}
	ts := []unix.Timespec{timespec(atim), timespec(mtim)}
	if errno := experimentalsys.UnwrapOSError(unix.UtimesNanoAt(w.dir(), name, ts, unix.AT_SYMLINK_NOFOLLOW)); errno != 0 {
		return errno
	}
	g.note(true, changeWrite, w.reached(name))
	return 0
}

func timespec(ns int64) unix.Timespec {
	if ns == experimentalsys.UTIME_OMIT {
		return unix.Timespec{Nsec: utimeOmit}
	}
	return unix.NsecToTimespec(ns)
}

func statOf(st *unix.Stat_t) sys.Stat_t {
	mode := fs.FileMode(st.Mode & 0o777)
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		mode |= fs.ModeDir
	case unix.S_IFLNK:
		mode |= fs.ModeSymlink
	case unix.S_IFIFO:
		mode |= fs.ModeNamedPipe
	case unix.S_IFSOCK:
		mode |= fs.ModeSocket
	case unix.S_IFCHR:
		mode |= fs.ModeDevice | fs.ModeCharDevice
	case unix.S_IFBLK:
		mode |= fs.ModeDevice
	}
	return sys.Stat_t{
		Dev: asUint64(st.Dev), Ino: st.Ino, Mode: mode, Nlink: asUint64(st.Nlink), Size: st.Size,
		Atim: unix.TimespecToNsec(st.Atim), Mtim: unix.TimespecToNsec(st.Mtim), Ctim: unix.TimespecToNsec(st.Ctim),
	}
}

type fileLog struct {
	read, created, changed, renamed, deleted []string
	more                                     int
}

func (l *fileLog) count() int {
	return len(l.read) + len(l.created) + len(l.changed) + len(l.renamed) + len(l.deleted)
}

func (l *fileLog) add(list *[]string, p string) {
	if slices.Contains(*list, p) {
		return
	}
	if l.count() >= domain.MaxDoorFilePaths {
		l.more++
		return
	}
	*list = append(*list, p)
}

func (l *fileLog) note(write bool, change, p string) {
	switch {
	case !write:
		l.add(&l.read, p)
	case change == changeCreate:
		l.add(&l.created, p)
	case change == changeDelete:
		l.add(&l.deleted, p)
	default:
		l.add(&l.changed, p)
	}
}

func (l *fileLog) noteRename(from, to string) { l.add(&l.renamed, from+" → "+to) }

func (l *fileLog) summary() *domain.DoorFiles {
	if l.count() == 0 && l.more == 0 {
		return nil
	}
	return &domain.DoorFiles{Read: l.read, Created: l.created, Changed: l.changed, Renamed: l.renamed, Deleted: l.deleted, More: l.more}
}

func filesDoor(e domain.ActiveExtension) permission.DoorKind {
	if e.Holds(permission.DoorFilesWrite) {
		return permission.DoorFilesWrite
	}
	return permission.DoorFilesRead
}

func (d *doorCall) fail(err error) experimentalsys.Errno {
	d.keepFatal(err)
	return experimentalsys.EACCES
}

func (d *doorCall) fileAnswer(f domain.DoorFile) experimentalsys.Errno {
	if refused, ok := d.refusedPaths[f.Path]; ok {
		return refused
	}
	if d.ops >= domain.MaxDoorOperations {
		f.OverLimit = fmt.Sprintf("this request already made %d recorded operations", domain.MaxDoorOperations)
	}
	d.timer.Pause()
	answer, err := d.keeper.File(d.ctx, d.scope, f)
	d.timer.Resume(0)
	if err != nil {
		return d.fail(err)
	}
	if answer.Asked {
		d.ops++
	}
	if answer.Refused != nil {
		if d.refusedPaths == nil {
			d.refusedPaths = map[string]experimentalsys.Errno{}
		}
		d.refusedPaths[f.Path] = experimentalsys.EACCES
		return experimentalsys.EACCES
	}
	return 0
}

func (d *doorCall) recordFiles(ctx context.Context) {
	if d == nil || d.keeper == nil {
		return
	}
	files := d.files.summary()
	if files == nil {
		return
	}
	d.record(ctx, domain.DoorUse{Door: filesDoor(d.ext), Files: files})
}
