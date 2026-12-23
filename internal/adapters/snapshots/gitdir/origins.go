package gitdir

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	clockStep    = 10 * time.Millisecond
	lastTakeFile = "last-take"
)

var errLastTakeFormat = errors.New("the record of the last snapshot has a format Zest can't read")

type freshFile struct {
	name string
	file seenFile
}

func (f seenFile) oldest() int64 {
	if f.born == 0 {
		return f.modified
	}
	return min(f.born, f.modified)
}

func (r *Repo) noteOrigins(reading modeReading, found []seenFile, fresh []freshFile) {
	if r.seen == nil {
		return
	}
	known := make(map[fileID]int64, len(r.seenFiles))
	origins := map[fileID]stamp{}
	for i, f := range r.seenFiles {
		if !f.known {
			continue
		}
		known[f.id.inIndex()] = f.modified
		if origin := r.lastModes[r.seen[i].name].origin; origin != (stamp{}) {
			origins[f.id.inIndex()] = origin
		}
	}
	for _, f := range fresh {
		id := f.file.id.inIndex()
		if !f.file.known {
			continue
		}
		since := f.file.oldest()
		if modified, taken := known[id]; taken {
			if f.file.born != 0 || f.file.modified == modified {
				continue
			}
			since = r.takenAt.UnixNano()
		}
		if at, ignored := r.ignoredSince(f.name); ignored {
			since = min(since, at)
		}
		if replaced := r.lastModes[f.name].origin; replaced != (stamp{}) {
			since = min(since, replaced.at)
		}
		if since < r.takenAt.UnixNano() {
			origins[id] = stamp{at: since, inode: f.file.id.inode}
		}
	}
	if len(origins) == 0 {
		return
	}
	mark := func(name string, f seenFile) {
		origin, ok := origins[f.id.inIndex()]
		if !f.known || !ok {
			return
		}
		p, listed := reading.modes[name]
		if !listed {
			p.mode = plainFileMode
		}
		p.origin = origin
		reading.modes[name] = p
	}
	for i, f := range found {
		mark(reading.entries[i].name, f)
	}
	for _, f := range fresh {
		mark(f.name, f.file)
	}
}

func (r *Repo) recallLastTake(ctx context.Context, g *git, index string) error {
	last, err := readLastTake(g.gitDir)
	if errors.Is(err, errLastTakeFormat) {
		r.left(r.id, err)
		return nil
	}
	if err != nil || last.id == "" {
		return err
	}
	idx, err := readIndex(index)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	l, err := r.layoutOf(ctx, g, last.id)
	if err == nil {
		err = l.list(ctx, g)
	}
	if err != nil && ctx.Err() == nil {
		r.left(r.id, fmt.Errorf("reading the snapshot that the record of the last one names: %w", err))
		return nil
	}
	if err != nil {
		return err
	}
	idx.entries = slices.DeleteFunc(idx.entries, func(e indexEntry) bool { return l.files[e.name] == storedFile{} })
	files := make([]seenFile, len(idx.entries))
	for i, e := range idx.entries {
		id := fileID{device: uint64(binary.BigEndian.Uint32(e.stat[deviceOffset:])), inode: uint64(binary.BigEndian.Uint32(e.stat[inodeOffset:]))}
		files[i] = seenFile{known: true, id: id, modified: e.modified()}
	}
	r.seen, r.seenFiles, r.seenAt, r.lastModes = idx.entries, files, 0, l.modes
	r.takenAt, r.ignored = last.at, last.ignored
	return nil
}

type lastTake struct {
	id      string
	at      time.Time
	ignored map[string]int64
}

func (r *Repo) writeLastTake(gitDir, id string) error {
	body := []byte(id + "\x00" + strconv.FormatInt(r.takenAt.UnixNano(), 10) + "\x00")
	for _, name := range slices.Sorted(maps.Keys(r.ignored)) {
		body = append(body, strconv.FormatInt(r.ignored[name], 10)+" "+name+"\x00"...)
	}
	path := filepath.Join(gitDir, lastTakeFile)
	if err := os.WriteFile(path+".part", body, keptFileMode); err != nil {
		return fmt.Errorf("recording the snapshot: %w", err)
	}
	if err := os.Rename(path+".part", path); err != nil {
		return fmt.Errorf("recording the snapshot: %w", err)
	}
	return nil
}

func readLastTake(gitDir string) (lastTake, error) {
	body, err := os.ReadFile(filepath.Join(gitDir, lastTakeFile))
	if errors.Is(err, fs.ErrNotExist) {
		return lastTake{}, nil
	}
	if err != nil {
		return lastTake{}, fmt.Errorf("reading the record of the last snapshot: %w", err)
	}
	fields := strings.Split(strings.TrimSuffix(string(body), "\x00"), "\x00")
	if len(fields) < 2 {
		return lastTake{}, errLastTakeFormat
	}
	at, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return lastTake{}, errLastTakeFormat
	}
	last := lastTake{id: fields[0], at: time.Unix(0, at), ignored: map[string]int64{}}
	for _, field := range fields[2:] {
		since, name, found := strings.Cut(field, " ")
		at, err := strconv.ParseInt(since, 10, 64)
		if err != nil || !found {
			return lastTake{}, errLastTakeFormat
		}
		last.ignored[name] = at
	}
	return last, nil
}

func (r *Repo) ignoredSince(name string) (int64, bool) {
	if at, ok := r.ignored[name]; ok {
		return at, true
	}
	for folder := range foldersAbove(name) {
		if at, ok := r.ignored[folder]; ok {
			return at, true
		}
	}
	return 0, false
}

func (r *Repo) listIgnored(ctx context.Context, g *git, started time.Time) (map[string]int64, error) {
	out, _, err := g.output(ctx, nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	ignored := map[string]int64{}
	for name := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		if len(name) == 0 {
			continue
		}
		at, before := r.ignoredSince(string(name))
		if !before {
			at = started.UnixNano()
		}
		ignored[string(name)] = at
	}
	for name, at := range r.ignored {
		for folder := range foldersAbove(name) {
			if since, ok := ignored[folder]; ok {
				ignored[folder] = min(since, at)
			}
		}
	}
	return ignored, nil
}

func (w *undoWork) older(name string) bool {
	origin := w.after.modes[name].origin
	return origin != (stamp{}) && !w.origins[origin] && origin.at < w.plan.Target.At.Add(-clockStep).UnixNano()
}

func (l *layout) origins() map[stamp]bool {
	found := map[stamp]bool{}
	for _, p := range l.modes {
		if p.origin != (stamp{}) {
			found[p.origin] = true
		}
	}
	return found
}
