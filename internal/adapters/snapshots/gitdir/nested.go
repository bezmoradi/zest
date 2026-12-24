package gitdir

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const headFile = "HEAD"

var gitFolderParts = []string{
	"HEAD/", "FETCH_HEAD/", "ORIG_HEAD/", "MERGE_HEAD/", "COMMIT_EDITMSG/", "config/", "config.worktree/", "description/", "index/", "packed-refs/", "shallow/",
	"branches/", "hooks/", "info/", "lfs/", "logs/", "modules/", "objects/", "refs/", "reftable/", "worktrees/",
}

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

func (p *project) isGitFolder(folder string) (bool, error) {
	inside := strings.TrimPrefix(folder, rootFolder)
	head, err := p.look(inside + headFile)
	if err != nil || head.kind == folderMissing || head.kind == folderHidden {
		return false, err
	}
	for _, part := range []string{"objects/", "refs/"} {
		if state, err := p.look(inside + part); err != nil || state.kind != folderReal {
			return false, err
		}
	}
	return true, nil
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

func (w *undoWork) leaveOutOpened(p *project) error {
	for name := range w.after.files {
		if !w.before.modes.inRepository(name) {
			continue
		}
		info, err := p.lstat(name)
		if err != nil {
			return err
		}
		if info != nil && (!w.older(name) || info.ModTime().After(w.plan.Target.At)) {
			w.leaveOut(name, domain.WasRepository)
		}
	}
	return nil
}

func (m pathModes) inRepository(name string) bool {
	for folder := range foldersAbove(name) {
		if m[folder].nested {
			return true
		}
	}
	return false
}

func (w *undoWork) stillChanged(p *project, name string, c change, tellsNew bool) (bool, error) {
	if domain.IsFolder(name) || c.oldMode == absent && !tellsNew {
		return false, nil
	}
	if above, err := p.replacedAbove(name); err != nil || above != "" {
		return c.oldMode != absent, err
	}
	info, err := p.root.Lstat(localPath(name))
	switch {
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
		return c.oldMode != absent, nil
	case errors.Is(err, fs.ErrPermission):
		return true, nil
	case err != nil:
		return false, fmt.Errorf("reading %s: %w", name, err)
	case c.oldMode == absent:
		return true, nil
	case info.Mode().IsRegular() && info.Mode()&keptModeBits != w.before.modes.of(name):
		return true, nil
	case c.oldMode == modeChanged:
		return false, nil
	}
	id, err := p.blobID(name, info)
	if errors.Is(err, fs.ErrPermission) {
		return true, nil
	}
	return id != c.oldID, err
}

func (p *project) blobID(name string, info fs.FileInfo) (id string, err error) {
	var content io.Reader
	size := info.Size()
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		to, err := p.root.Readlink(localPath(name))
		if err != nil {
			return "", fmt.Errorf("reading the link %s: %w", name, cause(err))
		}
		content, size = strings.NewReader(to), int64(len(to))
	case info.Mode().IsRegular():
		f, err := p.root.Open(localPath(name))
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", name, cause(err))
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		content = f
	default:
		return "", nil
	}
	h := sha1.New()
	if _, err := io.Copy(h, io.MultiReader(strings.NewReader(fmt.Sprintf("blob %d\x00", size)), content)); err != nil {
		return "", fmt.Errorf("reading %s: %w", name, cause(err))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
