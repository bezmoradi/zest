package gitdir

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	probedNames   = 64
	probedFolders = 64
)

type spelling struct {
	changed time.Time
	names   map[string]bool
	byFold  map[string]string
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

type caseRule int

const (
	caseUnknown caseRule = iota
	caseKept
	caseFolded
)

func probeCase(root string) (caseRule, error) {
	folders := []string{root}
	for i := 0; i < len(folders) && i < probedFolders; i++ {
		rule, inside, err := probeNames(folders[i])
		if err != nil && i == 0 {
			return caseUnknown, fmt.Errorf("opening the project folder: %w", err)
		}
		if err != nil {
			continue
		}
		if rule == caseUnknown && i == 0 {
			rule = probeRootName(root)
		}
		if rule != caseUnknown {
			return rule, nil
		}
		folders = append(folders, inside...)
	}
	return caseUnknown, nil
}

func probeNames(folder string) (rule caseRule, inside []string, err error) {
	dir, err := os.Open(folder)
	if err != nil {
		return caseUnknown, nil, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	entries, err := dir.ReadDir(probedNames)
	if err != nil && len(entries) == 0 {
		return caseUnknown, nil, nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	for _, e := range entries {
		if !slices.Contains(names, otherCase(e.Name())) {
			if rule := probeName(folder, e.Name()); rule != caseUnknown {
				return rule, nil, nil
			}
		}
		if e.IsDir() {
			inside = append(inside, filepath.Join(folder, e.Name()))
		}
	}
	return caseUnknown, inside, nil
}

func probeRootName(root string) caseRule {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return caseUnknown
	}
	above := filepath.Dir(real)
	inside, err := os.Lstat(real)
	if err != nil {
		return caseUnknown
	}
	outside, err := os.Lstat(above)
	if err != nil || !sameDevice(inside, outside) {
		return caseUnknown
	}
	return probeName(above, filepath.Base(real))
}

func sameDevice(a, b fs.FileInfo) bool {
	x, known := a.Sys().(*syscall.Stat_t)
	y, alsoKnown := b.Sys().(*syscall.Stat_t)
	return known && alsoKnown && x.Dev == y.Dev
}

func probeName(folder, name string) caseRule {
	other := otherCase(name)
	if other == name || !strings.EqualFold(other, name) {
		return caseUnknown
	}
	info, err := os.Lstat(filepath.Join(folder, name))
	if err != nil {
		return caseUnknown
	}
	same, err := os.Lstat(filepath.Join(folder, other))
	switch {
	case err == nil && os.SameFile(info, same):
		return caseFolded
	case err == nil || errors.Is(err, fs.ErrNotExist):
		return caseKept
	}
	return caseUnknown
}

func (r *Repo) decideCase(ctx context.Context, g *git) error {
	if r.caseRule == caseUnknown {
		rule, err := probeCase(r.root)
		if err != nil {
			return err
		}
		if rule == caseUnknown {
			if rule, err = g.probedCase(ctx); err != nil {
				return err
			}
		}
		r.caseRule = rule
	}
	g.foldsCase = r.caseRule == caseFolded
	g.caseSetting = []string{"-c", "core.ignoreCase=" + strconv.FormatBool(g.foldsCase)}
	return nil
}

func (g *git) probedCase(ctx context.Context) (caseRule, error) {
	out, err := g.run(ctx, nil, "config", "--type=bool", "--default=false", "--get", "core.ignoreCase")
	if err != nil {
		return caseUnknown, err
	}
	if strings.TrimSpace(string(out)) == "true" {
		return caseFolded, nil
	}
	return caseKept, nil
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
		if other, ok := r.spelled[listed].byFold[folded(base)]; ok {
			base = other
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
	found := spelling{changed: info.ModTime(), names: make(map[string]bool, len(listed)), byFold: make(map[string]string, len(listed))}
	for _, e := range listed {
		found.names[e.Name()] = true
		found.byFold[folded(e.Name())] = e.Name()
	}
	return found, nil
}
