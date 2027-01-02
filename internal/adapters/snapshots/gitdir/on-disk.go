package gitdir

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

func (w *undoWork) seeIgnored(ctx context.Context, p *project, changed, drifted, different map[string]change) error {
	var unlisted []string
	for name := range changed {
		if _, listed := w.now.files[name]; !listed && !domain.IsFolder(name) && !w.now.modes.hid(name) {
			unlisted = append(unlisted, name)
		}
	}
	asAfter, err := w.stillAs(ctx, p, w.after, unlisted)
	if err != nil {
		return err
	}
	asBefore, err := w.stillAs(ctx, p, w.before, unlisted)
	if err != nil {
		return err
	}
	for _, name := range asAfter {
		delete(drifted, name)
	}
	for _, name := range unlisted {
		if changed[name].oldMode != absent {
			continue
		}
		there, err := p.stillThere(name)
		if err != nil {
			return err
		}
		if there {
			different[name] = changed[name]
		}
	}
	for _, name := range asBefore {
		delete(different, name)
	}
	return nil
}

func (w *undoWork) stillAs(ctx context.Context, p *project, l *layout, names []string) ([]string, error) {
	found := map[string]fs.FileInfo{}
	var ids [][]byte
	for _, name := range names {
		stored, held := l.files[name]
		if !held || l.modes.hid(name) {
			continue
		}
		info, err := p.lstat(name)
		if err != nil {
			return nil, err
		}
		if info == nil || (info.Mode()&fs.ModeSymlink != 0) != (stored.mode == linkEntry) || info.Mode().IsRegular() && info.Mode()&keptModeBits != l.modes.of(name) {
			continue
		}
		if repository, err := w.repositoryOf(p, name); err != nil {
			return nil, err
		} else if repository != "" {
			continue
		}
		if there, err := p.stillThere(name); err != nil {
			return nil, err
		} else if !there {
			continue
		}
		found[name], ids = info, append(ids, []byte(stored.id))
	}
	if len(found) == 0 {
		return nil, nil
	}
	sizes, err := w.git.sizes(ctx, ids)
	if err != nil {
		return nil, err
	}
	var same []string
	for name, info := range found {
		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		stored := l.files[name].id
		if size, known := sizes[stored]; !known || size != info.Size() {
			continue
		}
		id, err := p.blobID(name, info)
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if id == stored {
			same = append(same, name)
		}
	}
	return same, nil
}

func (p *project) stillThere(name string) (bool, error) {
	info, err := p.lstat(name)
	if err != nil || info == nil || info.IsDir() {
		return false, err
	}
	actual, err := p.spelled(name, func(string) bool { return false })
	if err != nil || actual != name {
		return false, err
	}
	folder, base := path.Split(name)
	listed, ok := p.listed[cmp.Or(folder, rootFolder)]
	return !ok || len(listed.names) == 0 || listed.names[base], nil
}

func (g *git) sizes(ctx context.Context, ids [][]byte) (map[string]int64, error) {
	out, err := g.run(ctx, append(bytes.Join(ids, []byte{'\n'}), '\n'), "cat-file", "--batch-check=%(objectname) %(objectsize)")
	if err != nil {
		return nil, err
	}
	sizes := make(map[string]int64, len(ids))
	for line := range strings.Lines(string(out)) {
		id, text, _ := strings.Cut(strings.TrimSpace(line), " ")
		if size, err := strconv.ParseInt(text, 10, 64); err == nil {
			sizes[id] = size
		}
	}
	return sizes, nil
}
