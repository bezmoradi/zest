package gitdir

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

func (r *Repo) dropNested(ctx context.Context, g *git) error {
	if !r.indexRead {
		if _, err := r.withoutNested(filepath.Join(g.gitDir, "index")); err != nil {
			return err
		}
	}
	if len(r.nested) == 0 {
		return nil
	}
	var names []byte
	for _, name := range r.nested {
		names = append(append(names, name...), 0)
	}
	_, err := g.run(ctx, names, "update-index", "--force-remove", "-z", "--stdin")
	return err
}

func (r *Repo) withoutNested(index string) (snapshotIndex, error) {
	idx, err := readIndex(index)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return snapshotIndex{}, err
	}
	holders := quarantineHolders(idx.entries, r.movedGit)
	files := make([]indexEntry, 0, len(idx.entries))
	r.nested, r.leftOut = nil, holders
	for _, e := range idx.entries {
		switch {
		case e.mode == modeGitlink:
			r.nested = append(r.nested, e.name)
			r.leftOut = append(r.leftOut, e.name+"/")
		case !insideAny(holders, e.name):
			files = append(files, e)
		}
	}
	idx.entries, r.indexRead = files, true
	return idx, nil
}

func quarantineHolders(entries []indexEntry, prefix string) []string {
	var holders []string
	for _, e := range entries {
		at := strings.Index("/"+e.name, "/"+prefix)
		if at < 0 {
			continue
		}
		holder := e.name[:at]
		if holder == "" {
			first, _, _ := strings.Cut(e.name, "/")
			holder = first + "/"
		}
		if !slices.Contains(holders, holder) {
			holders = append(holders, holder)
		}
	}
	return holders
}

func insideAny(folders []string, name string) bool {
	return slices.ContainsFunc(folders, func(folder string) bool { return strings.HasPrefix(name+"/", folder) })
}
