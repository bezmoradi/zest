package gitdir

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	longOIDSize       = 32
	sharedIndexPrefix = "sharedindex."
	sharedExtension   = "link"
	sparseExtension   = "sdir"
	modeType          = 0o170000
	modeSparseFolder  = 0o040000
)

func TrackedFiles(index string) ([]string, error) {
	idx, oid, err := projectIndex(index)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", index, err)
	}
	entries := idx.entries
	for _, extension := range idx.extensions {
		switch {
		case extension.name == sharedExtension && len(extension.data) >= oid:
			base := extension.data[:oid]
			if bytes.Equal(base, make([]byte, oid)) {
				continue
			}
			shared := filepath.Join(filepath.Dir(index), sharedIndexPrefix+hex.EncodeToString(base))
			more, _, err := projectIndex(shared)
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", shared, err)
			}
			entries = append(entries, more.entries...)
		case extension.required() && extension.name != sparseExtension:
			return nil, fmt.Errorf("reading %s: %w", index, errIndexFormat)
		}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if kind := e.mode & modeType; kind == modeGitlink || kind == modeSparseFolder || e.name == "" {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(e.name)) {
			return nil, fmt.Errorf("reading %s: %w", index, errIndexFormat)
		}
		names = append(names, e.name)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func projectIndex(path string) (idx parsedIndex, oid int, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return parsedIndex{}, 0, err
	}
	if !info.Mode().IsRegular() || domain.SnapshotFits(info.Size()) != nil {
		return parsedIndex{}, 0, errIndexFormat
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return parsedIndex{}, 0, err
	}
	for _, oid = range []int{oidSize, longOIDSize} {
		if idx, err = parseIndex(data, oid); err == nil {
			return idx, oid, nil
		}
	}
	return parsedIndex{}, 0, err
}

type trackedOutside struct {
	files  []string
	closed []string
	shut   []string
}

func (r *Repo) trackedOutside(g *git, inside []string) (trackedOutside, error) {
	names, err := r.tracked(r.root)
	switch {
	case err == nil:
		r.lastTracked, r.trackedRead = names, true
	case !r.trackedRead:
		return trackedOutside{}, fmt.Errorf("finding the files git tracks: %w", err)
	default:
		r.left(r.id, fmt.Errorf("finding the files git tracks failed, so the snapshot goes by the last list: %w", err))
		names = r.lastTracked
	}
	if len(names) == 0 {
		return trackedOutside{}, nil
	}
	known := make(map[string]bool, len(inside))
	for _, name := range inside {
		known[g.key(name)] = true
	}
	var never []string
	for _, name := range slices.Concat(r.own(r.root), r.refused, r.shut, r.leftOut) {
		never = append(never, g.key(strings.TrimSuffix(name, "/")+"/"))
	}
	found := trackedOutside{}
	plain := map[string]bool{rootFolder: true}
	for _, name := range names {
		if known[g.key(name)] || insideAny(never, g.key(name)) {
			continue
		}
		if reached, err := r.throughPlainFolders(name, plain); err != nil {
			return trackedOutside{}, err
		} else if !reached {
			continue
		}
		info, err := lstatIn(r.root, name)
		switch {
		case errors.Is(err, fs.ErrPermission):
			found.shut = append(found.shut, closedFolder(r.root, name))
		case err != nil:
			return trackedOutside{}, err
		case info == nil || !info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0:
		case info.Mode().IsRegular() && !allows(r.root, name, mayRead):
			found.closed = append(found.closed, name)
		default:
			found.files = append(found.files, name)
		}
	}
	return found, nil
}

func (r *Repo) throughPlainFolders(name string, plain map[string]bool) (bool, error) {
	for folder := range foldersAbove(name) {
		known, seen := plain[folder]
		if !seen {
			info, err := lstatIn(r.root, strings.TrimSuffix(folder, "/"))
			if errors.Is(err, fs.ErrPermission) {
				return true, nil
			}
			if err != nil {
				return false, err
			}
			if known = info != nil && info.IsDir(); known {
				inner, err := lstatIn(r.root, folder+gitFolder)
				if err != nil && !errors.Is(err, fs.ErrPermission) {
					return false, err
				}
				known = inner == nil
			}
			plain[folder] = known
		}
		if !known {
			return false, nil
		}
	}
	return true, nil
}

func (r *Repo) addTracked(ctx context.Context, g *git, idx snapshotIndex, unseen *unreadable, files copied) (snapshotIndex, error) {
	names := make([]string, len(idx.entries))
	for i, e := range idx.entries {
		names[i] = e.name
	}
	started := time.Now()
	for {
		outside, err := r.trackedOutside(g, names)
		if err != nil {
			return snapshotIndex{}, err
		}
		if files == everyFile && len(outside.files) > 0 {
			_, err = g.run(ctx, bytes.Join(asBytes(outside.files), []byte{0}), "-c", packEveryFile, "update-index", "--add", "--remove", "-z", "--stdin")
			if ge, failed := errors.AsType[*gitError](err); failed && ge.metChangedFile() && time.Since(started) < rereadTimeout && hasTimeFor(ctx, rereadWait) {
				pause(ctx, rereadWait)
				continue
			}
			if err != nil {
				return snapshotIndex{}, err
			}
			if idx, err = r.withoutNested(filepath.Join(g.gitDir, "index")); err != nil {
				return snapshotIndex{}, err
			}
		}
		unseen.files = append(unseen.files, outside.closed...)
		unseen.folders = slices.Compact(slices.Sorted(slices.Values(slices.Concat(unseen.folders, outside.shut))))
		return idx, nil
	}
}
