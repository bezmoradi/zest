package shellparse

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

type disk struct {
	effort *domain.Effort
	links  *contain.Resolver
	kinds  map[string]kind
	globs  map[glob][]string
	homes  []string
	roots  []string
}

type glob struct {
	pattern  string
	settings domain.GlobSettings
}

type kind struct {
	mode    fs.FileMode
	exists  bool
	missing bool
}

func newDisk(effort *domain.Effort) *disk {
	d := &disk{effort: effort, kinds: map[string]kind{}, globs: map[glob][]string{}}
	d.links = contain.NewResolver(d.lookUp)
	return d
}

func (d *disk) lookUp(path string) (at contain.Reached, seen bool) {
	found := d.kindOf(path)
	if found.missing {
		return contain.Reached{}, true
	}
	if found.exists && found.mode&fs.ModeSymlink == 0 && !contain.OnDataVolume(path) {
		return contain.Reached{Path: path, Exists: true}, true
	}
	return domain.Look(d.effort, path, func() contain.Reached { return contain.LookUp(path) })
}

func (d *disk) kindOf(path string) kind {
	if known, ok := d.kinds[path]; ok {
		return known
	}
	if above, ok := d.kinds[filepath.Dir(path)]; ok && above.exists && !entersInto(above.mode) {
		return kind{missing: true}
	}
	found, seen := domain.Look(d.effort, path, func() kind {
		info, err := os.Lstat(path)
		if err != nil {
			return kind{missing: contain.Missing(err)}
		}
		return kind{mode: info.Mode().Type(), exists: true}
	})
	if seen {
		d.kinds[path] = found
	}
	return found
}

func (d *disk) lists(entry fs.DirEntry, folders []string) {
	found := kind{mode: entry.Type(), exists: true}
	for _, folder := range folders {
		d.kinds[filepath.Join(folder, entry.Name())] = found
	}
}

func entersInto(mode fs.FileMode) bool {
	return mode.IsDir() || mode&fs.ModeSymlink != 0
}

func (d *disk) exists(path string) bool {
	return d.kindOf(path).exists
}

func (d *disk) holdsNothing(path string) bool {
	found := d.kindOf(filepath.Clean(path))
	return found.missing || found.exists && !entersInto(found.mode)
}

func (d *disk) isFolder(path string) bool {
	return d.kindOf(path).mode.IsDir()
}

func (d *disk) text(path string) (string, bool) {
	type content struct {
		text string
		ok   bool
	}
	read, _ := domain.Look(d.effort, path, func() content {
		text, ok := readText(path)
		return content{text: text, ok: ok}
	})
	return read.text, read.ok
}

func (d *disk) mayOpen(folder, named string) bool {
	real, ok := d.links.RealPath(folder)
	return !ok || !contain.PrivateBeside(d.homes, append([]string{named}, d.roots...), real)
}

func (d *disk) ignored(files IgnoredFiles) func(path string, effort *domain.Effort) domain.IgnoreFinding {
	return func(path string, effort *domain.Effort) domain.IgnoreFinding {
		path = filepath.Clean(path)
		found := d.kindOf(path)
		if !found.exists {
			return domain.IgnoreFinding{}
		}
		return files.Ignored(path, found.mode.IsDir(), effort)
	}
}

func (d *disk) walk(files IgnoredFiles) domain.FolderWalk {
	return func(folder string, effort *domain.Effort, visit domain.FolderVisit) bool {
		if !d.isFolder(folder) {
			return !effort.MissedAny()
		}
		real, ok := d.links.RealPath(folder)
		if !ok {
			real = folder
		}
		named := append([]string{folder, real}, d.roots...)
		return files.Walk(folder, effort, func(inner string) bool {
			return !contain.PrivateBeside(d.homes, named, filepath.Join(real, strings.TrimPrefix(inner, folder)))
		}, visit)
	}
}

func (d *disk) expand(pattern string, settings domain.GlobSettings, effort *domain.Effort) (found []string, whole bool) {
	asked := glob{pattern: pattern, settings: settings}
	if known, ok := d.globs[asked]; ok {
		return slices.Clone(known), true
	}
	e := expansion{disk: d, settings: settings, effort: effort}
	root := filepath.VolumeName(pattern) + string(filepath.Separator)
	e.from(root, strings.Split(strings.TrimPrefix(pattern, root), string(filepath.Separator)))
	if !e.cut && !effort.Spent() {
		d.globs[asked] = slices.Clone(e.found)
	}
	return e.found, !e.cut
}
