package gitdir

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	batchFiles  = 256
	batchBytes  = 16 << 20
	timePerFile = 20 * time.Millisecond
)

func timeFor(files int) time.Duration {
	return time.Duration(files) * timePerFile
}

var errOtherNames = errors.New("its mode was left alone, since the file has another hard link, whose mode would change too")

type blobReader struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr bytes.Buffer
	asked  chan error
}

func (g *git) readBlobs(ctx context.Context) (*blobReader, error) {
	b := &blobReader{asked: make(chan error, 1), cmd: g.command(ctx, "cat-file", "--batch")}
	in, err := b.cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("opening git cat-file: %w", err)
	}
	out, err := b.cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("opening git cat-file: %w", err)
	}
	b.in, b.out, b.cmd.Stderr = in, bufio.NewReader(out), &b.stderr
	if err := b.cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting git cat-file: %w", err)
	}
	return b, nil
}

func (b *blobReader) ask(files []storedFile) {
	for _, f := range files {
		if _, err := io.WriteString(b.in, f.id+"\n"); err != nil {
			b.asked <- fmt.Errorf("asking git for a stored file: %w", err)
			return
		}
	}
	b.asked <- nil
}

func (b *blobReader) next() (content []byte, missing, err error) {
	header, err := b.out.ReadString('\n')
	if err != nil {
		return nil, nil, fmt.Errorf("reading a stored file from git: %w", err)
	}
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[1] != "blob" {
		return nil, fmt.Errorf("the snapshot doesn't hold it any more (git says %q)", strings.TrimSpace(header)), nil
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return nil, nil, fmt.Errorf("reading the size of a stored file: %w", err)
	}
	content = make([]byte, size+1)
	if _, err := io.ReadFull(b.out, content); err != nil {
		return nil, nil, fmt.Errorf("reading a stored file from git: %w", err)
	}
	return content[:size], nil, nil
}

func (b *blobReader) stop() {
	if err := b.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		b.stderr.WriteString(err.Error())
	}
}

func (b *blobReader) close() error {
	if err := errors.Join(<-b.asked, b.in.Close(), b.cmd.Wait()); err != nil {
		return fmt.Errorf("git cat-file: %w: %s", err, firstLine(b.stderr.String()))
	}
	return nil
}

type undoProgress struct {
	total int
	done  int
	tell  domain.UndoProgress
}

func (u *undoProgress) add(files int) {
	u.done += files
	if u.tell != nil {
		u.tell(u.done, u.total)
	}
}

type putBack struct {
	name     string
	at       int
	folder   uint64
	taken    *takenFile
	mode     fs.FileMode
	stored   storedFile
	content  []byte
	asBefore bool
	err      error
}

func (r *Repo) restore(ctx context.Context, g *git, k *folderKeeper, names []string, progress *undoProgress) (written map[string]bool, err error) {
	written = map[string]bool{}
	if len(names) == 0 {
		return written, nil
	}
	k.forget()
	errs := []error{k.respell(names), k.makeMissing(names)}
	k.forget()
	files := make([]putBack, 0, len(names))
	for _, name := range names {
		f := putBack{name: name, at: k.record.at[name], mode: k.work.before.modes.of(name), stored: k.work.before.files[name]}
		if above, err := k.replacedAbove(name); err != nil || above != "" {
			f.err = errors.Join(err, fmt.Errorf("%s isn't a folder now", above))
		}
		files = append(files, f)
	}
	unreadBefore := k.work.before.modes.unread
	if err := inParallel(ctx, len(files), func(i int) error {
		f := &files[i]
		if f.err == nil && (f.stored.id == "" || unreadBefore(f.name)) {
			f.asBefore, f.err = true, k.setFileMode(f.name, f.mode)
		} else if f.err == nil {
			f.asBefore, f.err = k.holdsStored(*f)
		}
		return nil
	}); err != nil && ctx.Err() == nil {
		return written, err
	}
	var missing []*putBack
	for i := range files {
		switch f := &files[i]; {
		case f.err != nil:
			errs = append(errs, fmt.Errorf("putting back %s: %w", f.name, k.withAdvice(f.name, f.err)))
		case f.asBefore:
			written[f.name] = true
		default:
			missing = append(missing, f)
			continue
		}
		progress.add(1)
	}
	if len(missing) > 0 && ctx.Err() == nil {
		errs = append(errs, r.writeMissing(ctx, g, k, missing, written, progress))
	}
	if ctx.Err() != nil {
		return written, nil
	}
	return written, fewErrors(errs)
}

func (r *Repo) writeMissing(ctx context.Context, g *git, k *folderKeeper, missing []*putBack, written map[string]bool, progress *undoProgress) error {
	blobs, err := g.readBlobs(ctx)
	if err != nil {
		return err
	}
	wanted := make([]storedFile, 0, len(missing))
	for _, f := range missing {
		wanted = append(wanted, f.stored)
	}
	go blobs.ask(wanted)
	var errs []error
	for next := 0; next < len(missing) && ctx.Err() == nil; {
		first, size := next, 0
		for ; next < len(missing) && next-first < batchFiles && size < batchBytes; next++ {
			var gitErr error
			f := missing[next]
			if f.content, f.err, gitErr = blobs.next(); gitErr != nil {
				blobs.stop()
				return errors.Join(fewErrors(errs), gitErr, blobs.close())
			}
			size += len(f.content)
		}
		batch := missing[first:next]
		if err := k.replace(context.WithoutCancel(ctx), batch); err != nil {
			errs = append(errs, err)
		}
		for _, f := range batch {
			f.content = nil
			if f.err != nil {
				errs = append(errs, fmt.Errorf("putting back %s: %w", f.name, k.withAdvice(f.name, f.err)))
			} else if f.asBefore {
				written[f.name] = true
			}
		}
		r.written += len(batch)
		progress.add(len(batch))
	}
	return errors.Join(fewErrors(errs), blobs.close())
}

func (p *project) holdsStored(f putBack) (bool, error) {
	info, err := p.root.Lstat(localPath(f.name))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, nil
	}
	if err != nil {
		return false, cause(err)
	}
	if (info.Mode()&fs.ModeSymlink != 0) != (f.stored.mode == linkEntry) {
		return false, nil
	}
	otherMode := info.Mode().IsRegular() && info.Mode()&keptModeBits != f.mode
	if otherMode && hasOtherNames(info) {
		return false, nil
	}
	id, err := p.blobID(f.name, info)
	if errors.Is(err, fs.ErrPermission) && otherMode {
		if err = p.setFileMode(f.name, f.mode); err == nil {
			id, err = p.blobID(f.name, info)
		}
	}
	if errors.Is(err, fs.ErrPermission) {
		return false, nil
	}
	if err != nil || id != f.stored.id {
		return false, cause(err)
	}
	if f.stored.mode == linkEntry {
		return true, nil
	}
	return true, p.setFileMode(f.name, f.mode)
}

func (p *project) setFileMode(name string, mode fs.FileMode) error {
	info, err := p.root.Lstat(localPath(name))
	if err != nil {
		return cause(err)
	}
	if !info.Mode().IsRegular() || info.Mode()&keptModeBits == mode {
		return nil
	}
	if hasOtherNames(info) {
		return errOtherNames
	}
	return cause(p.root.Chmod(localPath(name), mode))
}

func (k *folderKeeper) replace(ctx context.Context, batch []*putBack) error {
	if err := k.record.preparesParts(batch); err != nil {
		for _, f := range batch {
			f.err = errors.Join(f.err, err)
		}
		return nil
	}
	err := inParallel(ctx, len(batch), func(i int) error {
		if f := batch[i]; f.err == nil {
			f.err = k.prepare(f)
		}
		return nil
	})
	taken := make([]*takenFile, 0, len(batch))
	for _, f := range batch {
		if f.err == nil {
			taken = append(taken, f.taken)
		}
	}
	flushErr := k.setAside(ctx, taken)
	for _, f := range batch {
		if f.err == nil {
			f.err = f.taken.err
		}
	}
	return errors.Join(err, inParallel(ctx, len(batch), func(i int) error {
		f := batch[i]
		if f.err == nil {
			f.err = k.putInPlace(f, flushErr)
			f.asBefore = f.err == nil
		}
		if f.err != nil {
			f.err = errors.Join(f.err, k.removePart(f))
		}
		return nil
	}))
}

func (k *folderKeeper) prepare(f *putBack) error {
	f.taken = k.record.taking(f.name)
	if err := k.writePart(f); err != nil {
		return err
	}
	return k.removeEmptyFolder(f.name)
}

func (k *folderKeeper) putInPlace(f *putBack, flushErr error) error {
	return k.within(f.name, func(dir *os.Root, base string) error {
		if flushErr != nil && f.taken.copied {
			return errors.Join(flushErr, k.kept.giveBack(k.project, dir, f.taken, base))
		}
		for range mostTries {
			err := putInto(dir, k.record.part(f.at), base)
			if err == nil {
				k.record.clearsPart(f.name)
				return k.kept.drop(k.project, dir, f.taken)
			}
			if !errors.Is(err, fs.ErrExist) {
				return errors.Join(cause(err), k.kept.giveBack(k.project, dir, f.taken, base))
			}
			if err := k.kept.drop(k.project, dir, f.taken); err != nil {
				return err
			}
			f.taken = k.record.taking(f.name)
			if err := k.kept.take(k.project, f.taken); err != nil {
				return err
			}
			if err := k.kept.flush([]*takenFile{f.taken}); err != nil {
				return errors.Join(cause(err), k.kept.giveBack(k.project, dir, f.taken, base))
			}
		}
		return errors.Join(errComesBack, k.kept.giveBack(k.project, dir, f.taken, base))
	})
}

func (k *folderKeeper) removePart(f *putBack) error {
	err := k.within(f.name, func(dir *os.Root, _ string) error {
		err := dir.Remove(k.record.part(f.at))
		if errors.Is(err, fs.ErrNotExist) {
			var same bool
			if same, err = isFolderOf(dir, f.folder); err == nil && !same {
				return nil
			}
		}
		if err == nil {
			k.record.clearsPart(f.name)
		}
		return cause(err)
	})
	if isGone(err) {
		return nil
	}
	return err
}

func (k *folderKeeper) writePart(f *putBack) error {
	part := localPath(path.Join(path.Dir(f.name), k.record.part(f.at)))
	if f.stored.mode == linkEntry {
		err := k.root.Symlink(string(f.content), part)
		if err == nil {
			k.record.touches(f.name)
		}
		return cause(err)
	}
	file, err := k.root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, looseFileMode|ownerWrite)
	if err != nil {
		return cause(err)
	}
	k.record.touches(f.name)
	_, err = file.Write(f.content)
	if err == nil {
		err = file.Chmod(f.mode)
	}
	if err == nil {
		err = handToDisk(file)
	}
	return errors.Join(cause(err), cause(file.Close()))
}

func (p *project) removeEmptyFolder(name string) error {
	info, err := p.root.Lstat(localPath(name))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return nil
	}
	if err != nil {
		return cause(err)
	}
	inside, err := p.entries(name)
	if err != nil {
		return err
	}
	for _, e := range inside {
		if err := p.removeEmptyFolder(name + "/" + e.Name()); err != nil {
			return err
		}
	}
	return p.removeFolder(name)
}
