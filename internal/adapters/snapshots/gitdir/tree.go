package gitdir

import (
	"compress/zlib"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	modeFile       = 0o100644
	modeExecutable = 0o100755
	modeSymlink    = 0o120000
	modeGitlink    = 0o160000
	treeMode       = "40000"
	looseFileMode  = 0o444
	objectDirMode  = 0o700
)

type treeWriter struct {
	objects string
	stored  map[string]bool
	trees   int
}

func (w *treeWriter) write(entries []indexEntry) (string, error) {
	sum, err := w.tree(entries, 0)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(sum), nil
}

func (w *treeWriter) tree(entries []indexEntry, prefix int) ([]byte, error) {
	w.trees++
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
		case modeFile, modeExecutable, modeSymlink, modeGitlink:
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
	return w.store(body)
}

func (w *treeWriter) store(body []byte) ([]byte, error) {
	header := "tree " + strconv.Itoa(len(body)) + "\x00"
	h := sha1.New()
	h.Write([]byte(header))
	h.Write(body)
	sum := h.Sum(nil)
	id := hex.EncodeToString(sum)
	if w.stored[id] {
		return sum, nil
	}
	dir := filepath.Join(w.objects, id[:2])
	path := filepath.Join(dir, id[2:])
	if _, err := os.Lstat(path); err == nil {
		w.stored[id] = true
		return sum, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading the snapshot object %s: %w", id, err)
	}
	if err := os.MkdirAll(dir, objectDirMode); err != nil {
		return nil, fmt.Errorf("creating the snapshot object folder: %w", err)
	}
	if err := writeLoose(dir, path, header, body); err != nil {
		return nil, fmt.Errorf("writing the snapshot object %s: %w", id, err)
	}
	w.stored[id] = true
	return sum, nil
}

func writeLoose(dir, path, header string, body []byte) (err error) {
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
	if _, err := z.Write([]byte(header)); err != nil {
		return errors.Join(err, f.Close())
	}
	if _, err := z.Write(body); err != nil {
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
