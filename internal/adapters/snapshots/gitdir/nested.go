package gitdir

import (
	"context"
	"errors"
	"io/fs"
)

func (r *Repo) dropNested(ctx context.Context, g *git, index string) error {
	if !r.indexRead {
		if _, err := r.withoutNested(index); err != nil {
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
	files := make([]indexEntry, 0, len(idx.entries))
	r.nested = nil
	for _, e := range idx.entries {
		if e.mode == modeGitlink {
			r.nested = append(r.nested, e.name)
			continue
		}
		files = append(files, e)
	}
	idx.entries, r.indexRead = files, true
	return idx, nil
}
