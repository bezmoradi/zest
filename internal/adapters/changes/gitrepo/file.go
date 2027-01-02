package gitrepo

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const statusWhole = "whole"

func (f Finder) asTyped(root, path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return f.Home + string(filepath.Separator) + rest
	}
	if filepath.IsAbs(path) {
		return path
	}
	return root + string(filepath.Separator) + path
}

func (f Finder) IsFile(root, path string) bool {
	info, err := os.Stat(f.asTyped(root, path))
	return err == nil && !info.IsDir()
}

func (f Finder) IsThere(root, path string) bool {
	_, err := os.Stat(f.asTyped(root, path))
	return err == nil
}

func (f Finder) wholeFile(root string, target domain.ReviewTarget) (domain.ReviewChange, error) {
	typed := f.asTyped(root, target.File)
	abs := filepath.Clean(typed)
	real, err := filepath.EvalSymlinks(typed)
	if err != nil {
		return domain.ReviewChange{}, err
	}
	if tidied, err := filepath.EvalSymlinks(abs); err != nil || tidied != real {
		abs = real
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return domain.ReviewChange{}, err
	}
	shown, namedInside := within(root, abs)
	_, isInside := within(realRoot, real)
	refuse := func(why string) (domain.ReviewChange, error) {
		return domain.ReviewChange{}, domain.RefuseReview("`/review` doesn't review %s: %s", shown, why)
	}
	switch {
	case permission.SecretToRead(abs) || permission.SecretToRead(real):
		return refuse("its name looks secret, and a review sends the file to the model")
	case f.Own != nil && (f.Own(abs) || f.Own(real)):
		return refuse("it is one of Zest's own files")
	case namedInside && !isInside:
		return refuse("it is a link that leads outside the project. To review the file there, give its own path")
	case !isInside && target.InsideOnly:
		return refuse("it is outside the project, and read-only mode keeps a review inside it")
	}
	text, err := readText(real)
	switch {
	case errors.Is(err, errNotText):
		return refuse(err.Error())
	case err != nil:
		return domain.ReviewChange{}, err
	case strings.TrimSpace(text) == "":
		return refuse("it is empty")
	}
	return domain.ReviewChange{
		Top:     root,
		File:    shown,
		Files:   []domain.ReviewFile{{Path: shown, Status: statusWhole}},
		Hashes:  map[string]string{shown: fileHash(real)},
		Content: text,
	}, nil
}

func within(root, abs string) (shown string, inside bool) {
	rel, err := filepath.Rel(root, abs)
	if err != nil || !filepath.IsLocal(rel) {
		return abs, false
	}
	return rel, true
}

func (f Finder) movedFile(c domain.ReviewChange) []string {
	real, err := filepath.EvalSymlinks(f.asTyped(c.Top, c.File))
	if err != nil || fileHash(real) != c.Hashes[c.File] {
		return []string{c.File}
	}
	return nil
}

var errNotText = errors.New("it isn't a text file")

func readText(path string) (text string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errNotText
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	data, err := io.ReadAll(io.LimitReader(file, maxOutputBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxOutputBytes {
		return "", fmt.Errorf("the file is over %d MiB, more than a review reads", maxOutputBytes>>20)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", errNotText
	}
	return string(data), nil
}
