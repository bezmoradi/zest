package gitdir

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

const probedNames = 64

type spelling struct {
	changed time.Time
	names   map[string]bool
}

func folded(name string) string {
	return strings.Map(func(c rune) rune {
		least := c
		for next := unicode.SimpleFold(c); next != c; next = unicode.SimpleFold(next) {
			least = min(least, next)
		}
		return least
	}, name)
}

func otherCase(name string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsUpper(c) {
			return unicode.ToLower(c)
		}
		return unicode.ToUpper(c)
	}, name)
}

func foldsCase(root string) (folds bool, err error) {
	dir, err := os.Open(root)
	if err != nil {
		return false, fmt.Errorf("opening the project folder: %w", err)
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	names, err := dir.Readdirnames(probedNames)
	if err != nil && len(names) == 0 {
		return false, nil
	}
	for _, name := range names {
		other := otherCase(name)
		if !strings.EqualFold(other, name) || other == name || slices.Contains(names, other) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil {
			continue
		}
		same, err := os.Lstat(filepath.Join(root, other))
		return err == nil && os.SameFile(info, same), nil
	}
	return false, nil
}

func (r *Repo) asSpelled(ctx context.Context, entries []indexEntry) ([]indexEntry, error) {
	folders := indexFolders(entries)
	found := make([]spelling, len(folders))
	err := inParallel(ctx, len(folders), func(k int) error {
		var err error
		found[k], err = r.spellingIn(folders[k])
		return err
	})
	if err != nil {
		return nil, err
	}
	r.spelled = make(map[string]spelling, len(folders))
	for k, folder := range folders {
		r.spelled[folder] = found[k]
	}
	respelled := map[string]string{rootFolder: "", "": ""}
	for _, folder := range folders {
		if folder != rootFolder {
			respelled[folder] = r.spell(respelled, strings.TrimSuffix(folder, "/")) + "/"
		}
	}
	changed := false
	for i, e := range entries {
		if name := r.spell(respelled, e.name); name != e.name {
			entries[i].name, changed = name, true
		}
	}
	if changed {
		slices.SortFunc(entries, func(a, b indexEntry) int { return strings.Compare(a.name, b.name) })
	}
	return entries, nil
}

func (r *Repo) spell(respelled map[string]string, name string) string {
	cut := strings.LastIndexByte(name, '/') + 1
	folder, base := name[:cut], name[cut:]
	listed := folder
	if listed == "" {
		listed = rootFolder
	}
	names := r.spelled[listed].names
	if len(names) > 0 && !names[base] {
		for other := range names {
			if strings.EqualFold(other, base) {
				base = other
				break
			}
		}
	}
	return respelled[folder] + base
}

func (r *Repo) spellingIn(folder string) (spelling, error) {
	info, err := lstatIn(r.root, folder)
	if errors.Is(err, fs.ErrPermission) || err == nil && (info == nil || !info.IsDir()) {
		return spelling{}, nil
	}
	if err != nil {
		return spelling{}, err
	}
	if last, ok := r.spelled[folder]; ok && last.names != nil && last.changed.Equal(info.ModTime()) {
		return last, nil
	}
	listed, err := os.ReadDir(filepath.Join(r.root, filepath.FromSlash(folder)))
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
		return spelling{}, nil
	}
	if err != nil {
		return spelling{}, fmt.Errorf("listing the folder %s: %w", folder, err)
	}
	names := make(map[string]bool, len(listed))
	for _, e := range listed {
		names[e.Name()] = true
	}
	return spelling{changed: info.ModTime(), names: names}, nil
}
