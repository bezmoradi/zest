package shellparse

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	anyFolders     = "**"
	throughLinks   = "***"
	runesPerStep   = 8
	entriesAtATime = 1000
)

type expansion struct {
	disk     *disk
	named    string
	settings domain.GlobSettings
	effort   *domain.Effort
	found    []string
	cut      bool
}

func (e *expansion) from(folder string, parts []string) {
	literal := slices.IndexFunc(parts, func(part string) bool { return strings.ContainsAny(part, domain.GlobChars) })
	if literal < 0 {
		e.found = append(e.found, filepath.Join(append([]string{folder}, parts...)...))
		return
	}
	folder = filepath.Join(append([]string{folder}, parts[:literal]...)...)
	part, rest := []rune(parts[literal]), parts[literal+1:]
	followsAll := e.settings.Recursive && parts[literal] == throughLinks
	deep := followsAll || e.settings.Recursive && parts[literal] == anyFolders
	if deep {
		e.from(folder, rest)
	}
	e.entries(folder, func(entry fs.DirEntry) {
		name := entry.Name()
		if !e.effort.Spend(1+len(part)/runesPerStep) || !e.reads(part, name) {
			return
		}
		path := filepath.Join(folder, name)
		link := entry.Type()&fs.ModeSymlink != 0
		switch {
		case deep && (entry.IsDir() || followsAll && link):
			e.from(path, parts[literal:])
		case deep && len(rest) > 0 && !link:
		case len(rest) == 0:
			e.found = append(e.found, path)
		case !entersInto(entry.Type()):
		default:
			e.from(path, rest)
		}
	})
}

func (e *expansion) entries(folder string, visit func(entry fs.DirEntry)) {
	if e.cut {
		return
	}
	e.named = cmp.Or(e.named, folder)
	all, whole := e.listed(folder)
	if !whole {
		e.cut = true
		e.effort.Missed(folder)
		return
	}
	folders := []string{folder}
	if real, ok := e.disk.links.RealPath(folder); ok && real != folder {
		folders = append(folders, real)
	}
	for _, entry := range all {
		if e.cut = e.cut || !e.effort.MayLook(folder); e.cut || e.effort.Spent() {
			return
		}
		e.disk.lists(entry, folders)
		visit(entry)
	}
}

func (e *expansion) listed(folder string) (all []fs.DirEntry, whole bool) {
	if !e.effort.MayLook(folder) || !e.disk.mayOpen(folder, e.named) {
		return nil, false
	}
	type opened struct {
		folder *os.File
		err    error
	}
	at, seen := domain.Look(e.effort, folder, func() opened {
		f, err := contain.OpenFolder(folder)
		return opened{folder: f, err: err}
	})
	if !seen || at.err != nil {
		return nil, seen && contain.NeverLists(at.err)
	}
	type part struct {
		entries []fs.DirEntry
		err     error
	}
	ended := false
	for !ended && e.effort.Spend(1) && e.effort.MayLook(folder) {
		some, seen := domain.Look(e.effort, folder, func() part {
			entries, err := at.folder.ReadDir(entriesAtATime)
			return part{entries: entries, err: err}
		})
		if !seen {
			return nil, false
		}
		all, ended = append(all, some.entries...), errors.Is(some.err, io.EOF)
		if some.err != nil {
			break
		}
	}
	if closed := at.folder.Close(); closed != nil || !ended {
		return nil, false
	}
	slices.SortFunc(all, func(a, b fs.DirEntry) int { return cmp.Compare(a.Name(), b.Name()) })
	return all, true
}

func (e *expansion) reads(pattern []rune, name string) bool {
	if strings.HasPrefix(name, ".") && !e.settings.Hidden && pattern[0] != '.' {
		return false
	}
	return domain.MatchShellGlob(pattern, name, e.settings.AnyCase)
}
