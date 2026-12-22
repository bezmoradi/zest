package gitdir

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	plainFileMode   fs.FileMode = 0o644
	plainFolderMode fs.FileMode = 0o755
	keptModeBits                = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky
	modesSeparator              = "+"
	unseenMark                  = '!'
	nestedMark                  = '@'
	unixSetuid                  = 0o4000
	unixSetgid                  = 0o2000
	unixSticky                  = 0o1000
	lstatWorkers                = 16
)

var errModesFormat = errors.New("a snapshot's list of modes has a format Zest can't read")

type pathMode struct {
	mode   fs.FileMode
	unseen bool
	nested bool
}

type pathModes map[string]pathMode

func (m pathModes) of(name string) fs.FileMode {
	if p, ok := m[name]; ok {
		return p.mode
	}
	return plainMode(name)
}

func (m pathModes) hid(name string) bool {
	if m[name].unseen || m[name+"/"].unseen {
		return true
	}
	for folder := range foldersAbove(name) {
		if m[folder].unseen {
			return true
		}
	}
	return false
}

func (m pathModes) inNested(name string) bool {
	for folder := range foldersAbove(name) {
		if m[folder].nested {
			return true
		}
	}
	return false
}

func plainMode(name string) fs.FileMode {
	if domain.IsFolder(name) {
		return plainFolderMode
	}
	return plainFileMode
}

func splitID(id string) (tree, modes string, err error) {
	tree, modes, _ = strings.Cut(id, modesSeparator)
	if !isObjectID(tree) || (modes != "" && !isObjectID(modes)) {
		return "", "", fmt.Errorf("%q isn't a snapshot ID", id)
	}
	return tree, modes, nil
}

func isObjectID(s string) bool {
	if len(s) != 2*oidSize {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func treeOf(id string) (string, error) {
	tree, _, err := splitID(id)
	return tree, err
}

type seenMode struct {
	mode fs.FileMode
	ok   bool
}

type unknownMode struct {
	index int
	last  seenMode
}

type modeReading struct {
	entries []indexEntry
	modes   pathModes
	hidden  map[string]bool
}

func (r *Repo) readModes(ctx context.Context, indexPath string, entries []indexEntry, unseen []string) (modeReading, error) {
	found := make([]seenMode, len(entries))
	var unknown []unknownMode
	j := 0
	for i, e := range entries {
		if e.mode != modeFile && e.mode != modeExecutable {
			continue
		}
		for j < len(r.seen) && r.seen[j].name < e.name {
			j++
		}
		var last seenMode
		if j < len(r.seen) && r.seen[j].name == e.name {
			last = r.seenModes[j]
			if last.ok && bytes.Equal(r.seen[j].stat, e.stat) && binary.BigEndian.Uint32(e.stat) < r.seenAt {
				found[i] = last
				continue
			}
		}
		unknown = append(unknown, unknownMode{index: i, last: last})
	}
	hidden := make([]bool, len(entries))
	err := inParallel(ctx, len(unknown), func(k int) error {
		u := unknown[k]
		info, err := lstatIn(r.root, entries[u.index].name)
		switch {
		case errors.Is(err, fs.ErrPermission) && u.last.ok:
			found[u.index] = u.last
		case errors.Is(err, fs.ErrPermission):
			hidden[u.index] = true
		case err != nil:
			return err
		case info != nil && info.Mode().IsRegular():
			found[u.index] = seenMode{mode: info.Mode() & keptModeBits, ok: true}
		}
		return nil
	})
	if err != nil {
		return modeReading{}, err
	}
	var written uint32
	if info, err := os.Stat(indexPath); err == nil {
		written = uint32(info.ModTime().Unix())
	} else if !errors.Is(err, fs.ErrNotExist) {
		return modeReading{}, fmt.Errorf("reading the snapshot index: %w", err)
	}
	reading := modeReading{entries: entries, modes: pathModes{}, hidden: map[string]bool{}}
	if slices.Contains(hidden, true) {
		reading.entries = nil
		var modes []seenMode
		for i, e := range entries {
			if !hidden[i] {
				reading.entries, modes = append(reading.entries, e), append(modes, found[i])
				continue
			}
			reading.hidden[e.name] = true
			unseen = append(unseen, closedFolder(r.root, e.name))
		}
		found = modes
	}
	for i, f := range found {
		if f.ok && f.mode != plainFileMode {
			reading.modes[reading.entries[i].name] = pathMode{mode: f.mode}
		}
	}
	if err := r.readFolderModes(ctx, reading); err != nil {
		return modeReading{}, err
	}
	if err := r.readUnseenModes(reading, unseen); err != nil {
		return modeReading{}, err
	}
	if err := r.readNestedModes(reading); err != nil {
		return modeReading{}, err
	}
	r.seen, r.seenModes, r.seenAt, r.lastModes = reading.entries, found, written, reading.modes
	return reading, nil
}

func (r *Repo) readFolderModes(ctx context.Context, reading modeReading) error {
	folders := indexFolders(reading.entries)
	found := make([]fs.FileMode, len(folders))
	err := inParallel(ctx, len(folders), func(k int) error {
		found[k] = plainFolderMode
		info, err := lstatIn(r.root, folders[k])
		switch {
		case errors.Is(err, fs.ErrPermission):
			found[k] = r.lastModes.of(folders[k])
		case err != nil:
			return err
		case info != nil && info.IsDir():
			found[k] = info.Mode() & keptModeBits
		}
		return nil
	})
	if err != nil {
		return err
	}
	for k, mode := range found {
		if mode != plainFolderMode {
			reading.modes[folders[k]] = pathMode{mode: mode}
		}
	}
	return nil
}

func (r *Repo) readUnseenModes(reading modeReading, unseen []string) error {
	for _, name := range unseen {
		if !domain.IsFolder(name) && inIndex(reading.entries, name) {
			continue
		}
		info, err := lstatIn(r.root, name)
		if errors.Is(err, fs.ErrPermission) || err == nil && (info == nil || info.IsDir() != domain.IsFolder(name)) {
			continue
		}
		if err != nil {
			return err
		}
		reading.modes[name] = pathMode{mode: info.Mode() & keptModeBits, unseen: true}
	}
	return nil
}

func (r *Repo) readNestedModes(reading modeReading) error {
	for _, name := range r.leftOut {
		info, err := lstatIn(r.root, name)
		if errors.Is(err, fs.ErrPermission) || err == nil && info == nil {
			continue
		}
		if err != nil {
			return err
		}
		reading.modes[name] = pathMode{mode: info.Mode() & keptModeBits, unseen: true, nested: true}
	}
	return nil
}

func inIndex(entries []indexEntry, name string) bool {
	_, found := slices.BinarySearchFunc(entries, name, func(e indexEntry, name string) int { return strings.Compare(e.name, name) })
	return found
}

func lstatIn(root, name string) (fs.FileInfo, error) {
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	return info, nil
}

func closedFolder(root, name string) string {
	closed := rootFolder
	for folder := range foldersAbove(name) {
		if _, err := lstatIn(root, folder); err != nil {
			break
		}
		closed = folder
	}
	return closed
}

func inParallel(ctx context.Context, count int, work func(k int) error) error {
	workers := min(count, lstatWorkers)
	errs := make([]error, workers)
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for {
				k := int(next.Add(1)) - 1
				if k >= count {
					return
				}
				if errs[w] = cmp.Or(ctx.Err(), work(k)); errs[w] != nil {
					return
				}
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func encodeModes(modes pathModes) []byte {
	var body []byte
	for _, name := range slices.Sorted(maps.Keys(modes)) {
		switch {
		case modes[name].nested:
			body = append(body, nestedMark)
		case modes[name].unseen:
			body = append(body, unseenMark)
		}
		body = strconv.AppendUint(body, uint64(unixMode(modes[name].mode)), 8)
		body = append(body, ' ')
		body = append(body, name...)
		body = append(body, 0)
	}
	return body
}

func decodeModes(body []byte) (pathModes, error) {
	modes := pathModes{}
	for line := range bytes.SplitSeq(bytes.TrimSuffix(body, []byte{0}), []byte{0}) {
		if len(line) == 0 {
			continue
		}
		octal, name, found := bytes.Cut(line, []byte{' '})
		if !found || len(name) == 0 {
			return nil, errModesFormat
		}
		octal, nested := bytes.CutPrefix(octal, []byte{nestedMark})
		octal, unseen := bytes.CutPrefix(octal, []byte{unseenMark})
		bits, err := strconv.ParseUint(string(octal), 8, 32)
		if err != nil || bits&^0o7777 != 0 {
			return nil, errModesFormat
		}
		modes[string(name)] = pathMode{mode: goMode(uint32(bits)), unseen: unseen || nested, nested: nested}
	}
	return modes, nil
}

func unixMode(mode fs.FileMode) uint32 {
	bits := uint32(mode.Perm())
	if mode&fs.ModeSetuid != 0 {
		bits |= unixSetuid
	}
	if mode&fs.ModeSetgid != 0 {
		bits |= unixSetgid
	}
	if mode&fs.ModeSticky != 0 {
		bits |= unixSticky
	}
	return bits
}

func goMode(bits uint32) fs.FileMode {
	mode := fs.FileMode(bits) & fs.ModePerm
	if bits&unixSetuid != 0 {
		mode |= fs.ModeSetuid
	}
	if bits&unixSetgid != 0 {
		mode |= fs.ModeSetgid
	}
	if bits&unixSticky != 0 {
		mode |= fs.ModeSticky
	}
	return mode
}

func (r *Repo) modesOf(ctx context.Context, g *git, id string) (pathModes, error) {
	_, blob, err := splitID(id)
	if err != nil || blob == "" {
		return pathModes{}, err
	}
	if modes, ok := r.modes[blob]; ok {
		return modes, nil
	}
	body, err := g.run(ctx, nil, "cat-file", "blob", blob)
	if err != nil {
		return nil, err
	}
	modes, err := decodeModes(body)
	if err != nil {
		return nil, err
	}
	r.remember(blob, modes)
	return modes, nil
}

func (r *Repo) remember(blob string, modes pathModes) {
	if r.modes == nil {
		r.modes = map[string]pathModes{}
	}
	r.modes[blob] = modes
}
