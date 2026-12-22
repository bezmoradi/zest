package gitdir

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const clockStep = 10 * time.Millisecond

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
		known[f.id] = f.born
		if origin := r.lastModes[r.seen[i].name].origin; origin != (stamp{}) {
			origins[f.id] = origin
		}
	}
	for _, f := range fresh {
		born, seen := known[f.file.id]
		if !f.file.known || seen && f.file.born <= born {
			continue
		}
		since := f.file.oldest()
		if at, ignored := r.ignoredSince(f.name); ignored {
			since = min(since, at)
		}
		if replaced := r.lastModes[f.name].origin; replaced != (stamp{}) {
			since = min(since, replaced.at)
		}
		delete(origins, f.file.id)
		if since < r.takenAt.UnixNano() {
			origins[f.file.id] = stamp{at: since, inode: f.file.id.inode}
		}
	}
	if len(origins) == 0 {
		return
	}
	mark := func(name string, f seenFile) {
		origin, ok := origins[f.id]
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

func (r *Repo) recallLastTake(index string) error {
	info, err := os.Stat(index)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the snapshot index: %w", err)
	}
	last, err := readIndex(index)
	if err != nil {
		return err
	}
	files := make([]seenFile, len(last.entries))
	for i, e := range last.entries {
		id := fileID{device: uint64(binary.BigEndian.Uint32(e.stat[deviceOffset:])), inode: uint64(binary.BigEndian.Uint32(e.stat[inodeOffset:]))}
		files[i] = seenFile{known: true, id: id, born: math.MaxInt64}
	}
	r.seen, r.seenFiles, r.seenAt, r.takenAt = last.entries, files, 0, info.ModTime()
	return nil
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

func (w *undoWork) heldElsewhere(name string) bool {
	if w.holders == nil {
		w.holders = map[string][]string{}
		for other, f := range w.before.files {
			w.holders[f.id] = append(w.holders[f.id], other)
		}
	}
	for _, holder := range w.holders[w.after.files[name].id] {
		if _, changed := w.paths[holder]; w.since[w.key(holder)] || w.now.modes.unread(holder) || w.now.modes.closed(holder) {
			continue
		} else if !changed && w.now.files[holder] == w.before.files[holder] || changed && holder != name && !w.older(holder) {
			return true
		}
	}
	return false
}

func (w *undoWork) isOld(p *project, name string) (bool, error) {
	if domain.IsFolder(name) || w.heldElsewhere(name) {
		return false, nil
	}
	info, err := p.lstat(name)
	if err != nil || info == nil {
		return false, err
	}
	return w.older(name), nil
}
