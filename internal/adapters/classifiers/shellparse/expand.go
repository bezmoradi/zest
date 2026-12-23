package shellparse

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	anyFolders     = "**"
	runesPerStep   = 8
	entriesAtATime = 1000
)

type expansion struct {
	settings domain.GlobSettings
	effort   *domain.Effort
	found    []string
	cut      bool
}

func expandPattern(pattern string, settings domain.GlobSettings, effort *domain.Effort) (found []string, whole bool) {
	e := expansion{settings: settings, effort: effort}
	root := filepath.VolumeName(pattern) + string(filepath.Separator)
	e.from(root, strings.Split(strings.TrimPrefix(pattern, root), string(filepath.Separator)))
	return e.found, !e.cut
}

func (e *expansion) from(folder string, parts []string) {
	literal := slices.IndexFunc(parts, func(part string) bool { return strings.ContainsAny(part, domain.GlobChars) })
	if literal < 0 {
		e.found = append(e.found, filepath.Join(append([]string{folder}, parts...)...))
		return
	}
	folder = filepath.Join(append([]string{folder}, parts[:literal]...)...)
	part, rest := []rune(parts[literal]), parts[literal+1:]
	deep := e.settings.Recursive && parts[literal] == anyFolders
	if deep {
		e.from(folder, rest)
	}
	e.entries(folder, func(entry os.DirEntry) {
		name := entry.Name()
		if !e.effort.Spend(1+len(part)/runesPerStep) || !e.reads(part, name) {
			return
		}
		path := filepath.Join(folder, name)
		switch {
		case deep && entry.IsDir():
			e.from(path, parts[literal:])
		case deep && len(rest) > 0:
		case len(rest) == 0:
			e.found = append(e.found, path)
		default:
			e.from(path, rest)
		}
	})
}

func (e *expansion) entries(folder string, visit func(entry os.DirEntry)) {
	if e.cut || !e.effort.MayLook() {
		e.cut = true
		return
	}
	f, err := os.Open(folder)
	if err != nil {
		return
	}
	var all []os.DirEntry
	for err == nil && e.effort.Spend(1) && e.effort.MayLook() {
		var some []os.DirEntry
		some, err = f.ReadDir(entriesAtATime)
		all = append(all, some...)
	}
	e.cut = err == nil
	if f.Close() != nil {
		return
	}
	slices.SortFunc(all, func(a, b os.DirEntry) int { return cmp.Compare(a.Name(), b.Name()) })
	for _, entry := range all {
		e.cut = e.cut || !e.effort.MayLook()
		if e.cut || e.effort.Spent() {
			return
		}
		visit(entry)
	}
}

func (e *expansion) reads(pattern []rune, name string) bool {
	if strings.HasPrefix(name, ".") && !e.settings.Hidden && pattern[0] != '.' {
		return false
	}
	return domain.MatchShellGlob(pattern, name, e.settings.AnyCase)
}
