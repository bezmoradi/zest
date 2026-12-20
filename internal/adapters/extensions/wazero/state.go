package wazero

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	stateEntryBytes = 4 << 10
	usageSuffix     = ".usage"
	lockSuffix      = ".lock"
	stateLockWait   = 10 * time.Second
	stateLockPoll   = 10 * time.Millisecond
	usageFileMode   = 0o600
	countDigits     = 20
)

var (
	ErrStateBusy  = errors.New("a running session holds its state folder")
	errStateFull  = errors.New("the state folder is full")
	errNoDeadline time.Time
)

type stateCount struct {
	folder string
	mu     sync.Mutex
	usage  *os.File
	walked bool
}

func lockFile(ctx context.Context, path string, how int, deadline time.Time) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW|unix.O_CLOEXEC, usageFileMode)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	for {
		err := unix.Flock(int(f.Fd()), how|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			return nil, errors.Join(fmt.Errorf("locking %s: %w", path, err), f.Close())
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return nil, errors.Join(ErrStateBusy, f.Close())
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(context.Cause(ctx), f.Close())
		case <-time.After(stateLockPoll):
		}
	}
}

func unlockFile(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_UN)
	if err != nil {
		err = fmt.Errorf("unlocking %s: %w", f.Name(), err)
	}
	if cerr := f.Close(); cerr != nil {
		err = errors.Join(err, fmt.Errorf("closing %s: %w", f.Name(), cerr))
	}
	return err
}

func readCount(f *os.File) (int64, bool) {
	data, err := io.ReadAll(io.NewSectionReader(f, 0, 64))
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return n, err == nil && n >= 0
}

func writeCount(f *os.File, n int64) error {
	if _, err := f.WriteAt(fmt.Appendf(nil, "%*d\n", countDigits, n), 0); err != nil {
		return fmt.Errorf("writing the count %s: %w", f.Name(), err)
	}
	return nil
}

func measureFolder(ctx context.Context, folder string) (int64, error) {
	var total int64
	err := filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if p == folder {
			return nil
		}
		total += stateEntryBytes
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("counting the state folder %s: %w", folder, err)
	}
	return total, nil
}

func (c *stateCount) lock(ctx context.Context) (*os.File, error) {
	c.mu.Lock()
	if c.usage == nil {
		f, err := os.OpenFile(c.folder+usageSuffix, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW|unix.O_CLOEXEC, usageFileMode)
		if err != nil {
			c.mu.Unlock()
			return nil, fmt.Errorf("opening %s: %w", c.folder+usageSuffix, err)
		}
		c.usage = f
	}
	for {
		err := unix.Flock(int(c.usage.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return c.usage, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			c.mu.Unlock()
			return nil, fmt.Errorf("locking %s: %w", c.usage.Name(), err)
		}
		select {
		case <-ctx.Done():
			c.mu.Unlock()
			return nil, context.Cause(ctx)
		case <-time.After(stateLockPoll):
		}
	}
}

func (c *stateCount) unlock() error {
	defer c.mu.Unlock()
	if err := unix.Flock(int(c.usage.Fd()), unix.LOCK_UN); err != nil {
		return fmt.Errorf("unlocking %s: %w", c.usage.Name(), err)
	}
	return nil
}

func (c *stateCount) update(ctx context.Context, measure func() (int64, error), do func() (int64, error)) error {
	f, err := c.lock(ctx)
	if err != nil {
		return err
	}
	count, err := c.current(ctx, f)
	if err == nil {
		err = c.apply(f, count, measure, do)
	}
	return firstError(err, c.unlock())
}

func firstError(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func (c *stateCount) current(ctx context.Context, f *os.File) (int64, error) {
	count, ok := readCount(f)
	if ok && c.walked {
		return count, nil
	}
	count, err := measureFolder(ctx, c.folder)
	if err != nil {
		return 0, err
	}
	if err := f.Truncate(0); err != nil {
		return 0, fmt.Errorf("writing the count %s: %w", f.Name(), err)
	}
	if err := writeCount(f, count); err != nil {
		return 0, err
	}
	c.walked = true
	return count, nil
}

func (c *stateCount) apply(f *os.File, count int64, measure func() (int64, error), do func() (int64, error)) error {
	grow, err := measure()
	if err != nil {
		return err
	}
	if grow > 0 && count+grow > domain.StateCapBytes {
		return errStateFull
	}
	delta, err := do()
	if delta == 0 {
		return err
	}
	return firstError(err, writeCount(f, max(count+delta, 0)))
}

func (c *stateCount) start(ctx context.Context) (*os.File, error) {
	held, err := lockFile(ctx, c.folder+lockSuffix, unix.LOCK_SH, errNoDeadline)
	if err != nil {
		return nil, err
	}
	if _, err := c.read(ctx); err != nil {
		return nil, errors.Join(err, unlockFile(held))
	}
	return held, nil
}

func fileCost(dir int, name string) (int64, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dir, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return 0, nil
		}
		return 0, err
	}
	if st.Mode&unix.S_IFMT == unix.S_IFREG {
		return stateEntryBytes + st.Size, nil
	}
	return stateEntryBytes, nil
}

func fdSize(fd int) (int64, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return 0, err
	}
	return st.Size, nil
}

type stateFile struct {
	count  *stateCount
	door   *doorCall
	append bool
}

func (s *stateFile) write(f *os.File, size int, at int64, write func() (int, error)) (int, error) {
	if size == 0 {
		return write()
	}
	fd := int(f.Fd())
	var n int
	var before int64
	err := s.count.update(s.door.ctx, func() (int64, error) {
		var err error
		before, err = fdSize(fd)
		if err != nil {
			return 0, err
		}
		if at < 0 {
			at, err = f.Seek(0, io.SeekCurrent)
			if err != nil {
				return 0, err
			}
		}
		if s.append {
			at = before
		}
		return at + int64(size) - before, nil
	}, func() (int64, error) {
		var werr error
		n, werr = write()
		after, err := fdSize(fd)
		return after - before, firstError(werr, err)
	})
	if errors.Is(err, errStateFull) {
		s.door.storageFull()
		return 0, unix.EIO
	}
	return n, err
}

func (c *stateCount) read(ctx context.Context) (int64, error) {
	f, err := c.lock(ctx)
	if err != nil {
		return 0, err
	}
	count, err := c.current(ctx, f)
	return count, firstError(err, c.unlock())
}

func StateUsage(ctx context.Context, folder string) (int64, bool, error) {
	if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	c := &stateCount{folder: folder}
	size, err := c.read(ctx)
	if c.usage != nil {
		err = firstError(err, c.usage.Close())
	}
	return size, true, err
}

type StateFolderError struct {
	Path string
	Left int64
	Err  error
}

func (e *StateFolderError) Error() string {
	return fmt.Sprintf("couldn't delete %s: %v; %s is left", e.Path, e.Err, domain.StateSize(e.Left))
}

func (e *StateFolderError) Unwrap() error { return e.Err }

type HeldState struct {
	ctx    context.Context
	folder string
	lock   *os.File
}

func HoldState(ctx context.Context, folder string) (*HeldState, error) {
	if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
		return &HeldState{ctx: ctx, folder: folder}, nil
	}
	lock, err := lockFile(ctx, folder+lockSuffix, unix.LOCK_EX, time.Now().Add(stateLockWait))
	if err != nil {
		return nil, err
	}
	return &HeldState{ctx: ctx, folder: folder, lock: lock}, nil
}

func (h *HeldState) Release() error {
	if h.lock == nil {
		return nil
	}
	return unlockFile(h.lock)
}

func (h *HeldState) Clear() (int64, bool, error) {
	if h.lock == nil {
		return 0, false, nil
	}
	deleted, found, err := h.empty(false)
	return deleted, found, firstError(err, h.Release())
}

func (h *HeldState) Remove() (int64, bool, error) {
	if h.lock == nil {
		return 0, false, errors.Join(removeMissing(h.folder+usageSuffix), removeMissing(h.folder+lockSuffix))
	}
	deleted, found, err := h.empty(true)
	if err == nil {
		err = removeMissing(h.lock.Name())
	}
	return deleted, found, firstError(err, h.Release())
}

func removeMissing(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (h *HeldState) empty(remove bool) (int64, bool, error) {
	usage, err := lockFile(h.ctx, h.folder+usageSuffix, unix.LOCK_EX, errNoDeadline)
	if err != nil {
		return 0, false, err
	}
	deleted, found, err := emptyFolder(h.ctx, h.folder, remove)
	switch {
	case err == nil && remove:
		err = os.Remove(usage.Name())
	case err == nil:
		err = writeCount(usage, 0)
	}
	return deleted, found, firstError(err, unlockFile(usage))
}

func ClearState(ctx context.Context, folder string) (int64, bool, error) {
	held, err := HoldState(ctx, folder)
	if err != nil {
		return 0, false, err
	}
	return held.Clear()
}

func emptyFolder(ctx context.Context, folder string, remove bool) (int64, bool, error) {
	size, err := measureFolder(ctx, folder)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, true, err
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return 0, true, err
	}
	for _, e := range entries {
		p := filepath.Join(folder, e.Name())
		if err := os.RemoveAll(p); err != nil {
			left, lerr := measureFolder(ctx, folder)
			return size - left, true, errors.Join(&StateFolderError{Path: p, Left: left, Err: err}, lerr)
		}
	}
	if remove {
		return size, true, os.Remove(folder)
	}
	return size, size > 0, os.Chmod(folder, 0o700)
}
