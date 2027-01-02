package gitdir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type copied string

const (
	everyFile  copied = "-A"
	knownFiles copied = "-u"
)

func (g *git) dropFromIndex(ctx context.Context, names []string) error {
	_, err := g.run(ctx, bytes.Join(asBytes(names), []byte{0}), "update-index", "--force-remove", "-z", "--stdin")
	return err
}

func (r *Repo) acceptNewTimes(ctx context.Context, g *git) error {
	_, err := g.run(ctx, nil, "update-index", "-q", "--refresh")
	if _, failed := errors.AsType[*gitError](err); !failed || ctx.Err() != nil {
		return err
	}
	r.left(r.id, err)
	return removeLock(g.gitDir)
}

func (g *git) listFiles(ctx context.Context, which ...string) ([]string, error) {
	out, err := g.run(ctx, nil, append([]string{"ls-files", "-z"}, which...)...)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

func (r *Repo) dropUnfit(ctx context.Context, g *git) error {
	names, err := g.listFiles(ctx, "--modified")
	if err != nil {
		return err
	}
	var unfit []string
	for _, name := range names {
		info, err := lstatIn(r.root, name)
		if errors.Is(err, syscall.ELOOP) {
			unfit = append(unfit, name)
			continue
		}
		if errors.Is(err, fs.ErrPermission) || err == nil && info == nil {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && !domain.CopiedForUndo(info.Size()) && allows(r.root, name, mayRead) {
			unfit = append(unfit, name)
		}
	}
	if len(unfit) == 0 {
		return nil
	}
	return g.dropFromIndex(ctx, unfit)
}

func (r *Repo) indexRestored(ctx context.Context, g *git, before *layout, restored map[string]bool) error {
	names, err := g.listFiles(ctx, "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	covered := map[string][]string{}
	for _, name := range slices.Concat(names, r.lastTracked) {
		covered[g.key(name)] = append(covered[g.key(name)], name)
	}
	var dropped, added bytes.Buffer
	for name := range restored {
		stored, held := before.files[name]
		spellings := covered[g.key(name)]
		if !held || before.modes.unread(name) || len(spellings) == 0 {
			continue
		}
		for _, other := range spellings {
			if other != name {
				fmt.Fprintf(&dropped, "0 %s\t%s\x00", stored.id, other)
			}
		}
		fmt.Fprintf(&added, "%s %s\t%s\x00", stored.mode, stored.id, name)
	}
	if added.Len() == 0 {
		return nil
	}
	_, err = g.run(ctx, slices.Concat(dropped.Bytes(), added.Bytes()), "update-index", "-z", "--index-info")
	return err
}

func (l *layout) addNewFolders(ctx context.Context, g *git) error {
	names, err := g.listFiles(ctx, "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for _, name := range names {
		if domain.IsFolder(name) {
			l.folders[name] = true
			continue
		}
		for folder := range foldersAbove(name) {
			l.folders[folder] = true
		}
	}
	return nil
}
