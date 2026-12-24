package gitdir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	mayRead  uint32 = 4
	mayWrite uint32 = 2
	mayEnter uint32 = 1
)

type unreadable struct {
	files   []string
	folders []string
	special []string
	odd     []string
}

func allows(root, name string, access uint32) bool {
	return !errors.Is(syscall.Access(filepath.Join(root, filepath.FromSlash(name)), access), fs.ErrPermission)
}

func (r *Repo) findUnreadable(ctx context.Context, g *git) (unreadable, error) {
	idx, err := readIndex(filepath.Join(g.gitDir, "index"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return unreadable{}, err
	}
	out, err := g.run(ctx, nil, "ls-files", "-z", "--others", "--exclude-standard", "--directory")
	if err != nil {
		return unreadable{}, err
	}
	names := make([]string, 0, len(idx.entries))
	for _, e := range idx.entries {
		names = append(names, e.name)
	}
	folders := indexFolders(idx.entries)
	for name := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if name == "" {
			continue
		}
		if !domain.IsFolder(name) {
			names = append(names, name)
			continue
		}
		files, inside, err := r.walk(name)
		if err != nil {
			return unreadable{}, err
		}
		names, folders = append(names, files...), append(folders, inside...)
	}
	const (
		readable = iota
		closed
		special
	)
	states := make([]int, len(names))
	err = inParallel(ctx, len(names), func(k int) error {
		info, err := lstatIn(r.root, names[k])
		switch {
		case errors.Is(err, fs.ErrPermission):
		case err != nil:
			return err
		case info == nil || info.IsDir() || info.Mode()&fs.ModeSymlink != 0:
		case !info.Mode().IsRegular():
			states[k] = special
		case !allows(r.root, names[k], mayRead):
			states[k] = closed
		}
		return nil
	})
	if err != nil {
		return unreadable{}, err
	}
	var found unreadable
	for k, state := range states {
		switch state {
		case closed:
			found.files = append(found.files, names[k])
		case special:
			if k < len(idx.entries) {
				found.special = append(found.special, names[k])
			}
		}
	}
	for _, folder := range folders {
		if !allows(r.root, folder, mayRead|mayEnter) && !insideAny(found.folders, folder) {
			found.folders = append(found.folders, folder)
		}
	}
	for _, name := range slices.Concat(names, folders) {
		if name = strings.TrimSuffix(name, "/"); oneLine(name) != name {
			found.odd = append(found.odd, name)
		}
	}
	return found, nil
}

func (r *Repo) walk(folder string) (files, folders []string, err error) {
	err = filepath.WalkDir(filepath.Join(r.root, filepath.FromSlash(folder)), func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(r.root, path)
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, filepath.ToSlash(rel))
			return nil
		}
		if d.Name() == gitFolder {
			return fs.SkipDir
		}
		folders = append(folders, filepath.ToSlash(rel)+"/")
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("looking for what git can't read in %s: %w", folder, err)
	}
	return files, folders, nil
}

func (u unreadable) oneLineEach(messages string) string {
	messages = "\n" + messages
	for _, name := range u.odd {
		if strings.Contains(name, "\n") {
			for _, before := range []string{"'", `"`, "\n"} {
				messages = strings.ReplaceAll(messages, before+shownByGit(name), before+oneLine(name))
			}
		}
	}
	return strings.TrimPrefix(messages, "\n")
}

func (u unreadable) named(shown string, known []string) []string {
	names := slices.DeleteFunc(slices.Clone(u.odd), func(name string) bool { return oneLine(name) != shown || slices.Contains(known, name) })
	if len(names) == 0 {
		return []string{shown}
	}
	return names
}

func oneLine(name string) string {
	return strings.ReplaceAll(shownByGit(name), "\n", "?")
}

func shownByGit(name string) string {
	shown := []byte(name)
	for i, c := range shown {
		if (c < ' ' || c == 0x7f) && c != '\n' && c != '\t' {
			shown[i] = '?'
		}
	}
	return string(shown)
}

func (r *Repo) noteSpecial(names []string) {
	if r.special == nil {
		r.special = map[string]bool{}
	}
	for _, name := range names {
		r.special[name] = true
	}
	r.undropped = append(r.undropped, names...)
}

func (r *Repo) dropSpecial(ctx context.Context, g *git) error {
	if len(r.undropped) == 0 {
		return nil
	}
	if _, err := g.run(ctx, bytes.Join(asBytes(r.undropped), []byte{0}), "update-index", "--force-remove", "-z", "--stdin"); err != nil {
		return err
	}
	r.undropped = nil
	return nil
}

func (r *Repo) stillShut() []string {
	return slices.DeleteFunc(slices.Clone(r.shut), func(folder string) bool { return allows(r.root, folder, mayRead|mayEnter) })
}

func asBytes(names []string) [][]byte {
	out := make([][]byte, 0, len(names))
	for _, name := range names {
		out = append(out, []byte(name))
	}
	return out
}

func (r *Repo) stillSpecial() ([]string, error) {
	for name := range r.special {
		info, err := lstatIn(r.root, name)
		if err != nil && !errors.Is(err, fs.ErrPermission) {
			return nil, err
		}
		if err == nil && (info == nil || info.IsDir() || info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0) {
			delete(r.special, name)
		}
	}
	return slices.Sorted(maps.Keys(r.special)), nil
}
