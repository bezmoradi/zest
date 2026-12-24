package gitdir

import (
	"compress/zlib"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	modeFile       = 0o100644
	modeExecutable = 0o100755
	modeSymlink    = 0o120000
	modeGitlink    = 0o160000
	treeMode       = "40000"
	looseFileMode  = 0o400
	objectDirMode  = 0o700
)

type treeWriter struct {
	objects string
	stored  map[string]bool
	waiting map[string]looseObject
}

type looseObject struct {
	header string
	body   []byte
}

func (w *treeWriter) write(entries []indexEntry) (string, error) {
	sum, err := w.tree(entries, 0)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(sum), nil
}

func (w *treeWriter) tree(entries []indexEntry, prefix int) ([]byte, error) {
	var body []byte
	for i := 0; i < len(entries); {
		name := entries[i].name[prefix:]
		if dir, _, nested := strings.Cut(name, "/"); nested {
			inside := dir + "/"
			j := i + 1
			for j < len(entries) && strings.HasPrefix(entries[j].name[prefix:], inside) {
				j++
			}
			sub, err := w.tree(entries[i:j], prefix+len(inside))
			if err != nil {
				return nil, err
			}
			body = append(body, treeMode+" "+dir+"\x00"...)
			body = append(body, sub...)
			i = j
			continue
		}
		switch entries[i].mode {
		case modeFile, modeExecutable, modeSymlink:
		default:
			return nil, errIndexFormat
		}
		body = strconv.AppendUint(body, uint64(entries[i].mode), 8)
		body = append(body, ' ')
		body = append(body, name...)
		body = append(body, 0)
		body = append(body, entries[i].oid...)
		i++
	}
	return w.add("tree", body), nil
}

func (w *treeWriter) add(kind string, body []byte) []byte {
	header := kind + " " + strconv.Itoa(len(body)) + "\x00"
	h := sha1.New()
	h.Write([]byte(header))
	h.Write(body)
	sum := h.Sum(nil)
	id := hex.EncodeToString(sum)
	if !w.stored[id] {
		w.waiting[id] = looseObject{header: header, body: body}
	}
	return sum
}

func (w *treeWriter) store(ctx context.Context) error {
	ids := slices.Collect(maps.Keys(w.waiting))
	err := inParallel(ctx, len(ids), func(k int) error {
		return w.storeOne(ids[k])
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		w.stored[id] = true
	}
	clear(w.waiting)
	return nil
}

func (w *treeWriter) storeOne(id string) error {
	dir := filepath.Join(w.objects, id[:2])
	path := filepath.Join(dir, id[2:])
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("reading the snapshot object %s: %w", id, err)
	}
	if err := os.MkdirAll(dir, objectDirMode); err != nil {
		return fmt.Errorf("creating the snapshot object folder: %w", err)
	}
	if err := writeLoose(dir, path, w.waiting[id]); err != nil {
		return fmt.Errorf("writing the snapshot object %s: %w", id, err)
	}
	return nil
}

func writeLoose(dir, path string, object looseObject) (err error) {
	f, err := os.CreateTemp(dir, "tmp_obj_")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
		}
	}()
	z := zlib.NewWriter(f)
	if _, err := z.Write([]byte(object.header)); err != nil {
		return errors.Join(err, f.Close())
	}
	if _, err := z.Write(object.body); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := z.Close(); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := f.Chmod(looseFileMode); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
