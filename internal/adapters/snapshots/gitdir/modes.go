package gitdir

import (
	"bytes"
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
)

const (
	plainFileMode  fs.FileMode = 0o644
	keptModeBits               = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky
	modesSeparator             = "+"
	unixSetuid                 = 0o4000
	unixSetgid                 = 0o2000
	unixSticky                 = 0o1000
	lstatWorkers               = 16
)

var errModesFormat = errors.New("a snapshot's list of file modes has a format Zest can't read")

type fileModes map[string]fs.FileMode

func (m fileModes) of(name string) fs.FileMode {
	if mode, ok := m[name]; ok {
		return mode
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

func (r *Repo) readModes(ctx context.Context, indexPath string, entries []indexEntry) (fileModes, error) {
	found := make([]seenMode, len(entries))
	var unknown []int
	j := 0
	for i, e := range entries {
		if e.mode != modeFile && e.mode != modeExecutable {
			continue
		}
		for j < len(r.seen) && r.seen[j].name < e.name {
			j++
		}
		if j < len(r.seen) && r.seen[j].name == e.name && r.seenModes[j].ok && bytes.Equal(r.seen[j].stat, e.stat) && binary.BigEndian.Uint32(e.stat) < r.seenAt {
			found[i] = r.seenModes[j]
			continue
		}
		unknown = append(unknown, i)
	}
	if err := lstatModes(ctx, r.root, entries, unknown, found); err != nil {
		return nil, err
	}
	var written uint32
	if info, err := os.Stat(indexPath); err == nil {
		written = uint32(info.ModTime().Unix())
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading the snapshot index: %w", err)
	}
	r.seen, r.seenModes, r.seenAt = entries, found, written
	modes := fileModes{}
	for i, f := range found {
		if f.ok && f.mode != plainFileMode {
			modes[entries[i].name] = f.mode
		}
	}
	return modes, nil
}

func lstatModes(ctx context.Context, root string, entries []indexEntry, which []int, found []seenMode) error {
	workers := min(len(which), lstatWorkers)
	errs := make([]error, workers)
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for {
				k := int(next.Add(1)) - 1
				if k >= len(which) {
					return
				}
				if err := ctx.Err(); err != nil {
					errs[w] = err
					return
				}
				e := entries[which[k]]
				info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(e.name)))
				if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
					continue
				}
				if err != nil {
					errs[w] = fmt.Errorf("reading the mode of %s: %w", e.name, err)
					return
				}
				if info.Mode().IsRegular() {
					found[which[k]] = seenMode{mode: info.Mode() & keptModeBits, ok: true}
				}
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func encodeModes(modes fileModes) []byte {
	var body []byte
	for _, name := range slices.Sorted(maps.Keys(modes)) {
		body = strconv.AppendUint(body, uint64(unixMode(modes[name])), 8)
		body = append(body, ' ')
		body = append(body, name...)
		body = append(body, 0)
	}
	return body
}

func decodeModes(body []byte) (fileModes, error) {
	modes := fileModes{}
	for line := range bytes.SplitSeq(bytes.TrimSuffix(body, []byte{0}), []byte{0}) {
		if len(line) == 0 {
			continue
		}
		octal, name, found := bytes.Cut(line, []byte{' '})
		if !found || len(name) == 0 {
			return nil, errModesFormat
		}
		bits, err := strconv.ParseUint(string(octal), 8, 32)
		if err != nil || bits&^0o7777 != 0 {
			return nil, errModesFormat
		}
		modes[string(name)] = goMode(uint32(bits))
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

func (r *Repo) modesOf(ctx context.Context, g *git, id string) (fileModes, error) {
	_, blob, err := splitID(id)
	if err != nil || blob == "" {
		return fileModes{}, err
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

func (r *Repo) remember(blob string, modes fileModes) {
	if r.modes == nil {
		r.modes = map[string]fileModes{}
	}
	r.modes[blob] = modes
}

func (r *Repo) putModesBack(names []string, want fileModes) (err error) {
	if len(names) == 0 {
		return nil
	}
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return fmt.Errorf("opening the project folder: %w", err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the project folder: %w", cerr))
		}
	}()
	var errs []error
	for _, name := range names {
		local := filepath.FromSlash(name)
		info, err := root.Lstat(local)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reading the mode of %s: %w", name, err))
			continue
		}
		mode := want.of(name)
		if !info.Mode().IsRegular() || info.Mode()&keptModeBits == mode {
			continue
		}
		if err := root.Chmod(local, mode); err != nil {
			errs = append(errs, fmt.Errorf("putting back the mode of %s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}
