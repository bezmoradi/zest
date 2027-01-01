package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const clipboardName = "clipboard"

type Attachments struct {
	files     ports.ImageFiles
	clipboard ports.Clipboard
	limits    conversation.ImageLimits
	tempDir   string
	keys      func() []string
}

type noFile struct{ path string }

func (e noFile) Error() string { return e.path + ": no such file" }

func (e noFile) Unwrap() error { return fs.ErrNotExist }

func NewAttachments(files ports.ImageFiles, clipboard ports.Clipboard, limits conversation.ImageLimits, tempDir string, hiddenKeys func() []string) *Attachments {
	return &Attachments{files: files, clipboard: clipboard, limits: limits, tempDir: tempDir, keys: hiddenKeys}
}

func (a *Attachments) File(path string) (conversation.Prepared, error) {
	data, err := a.files.ReadImage(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return conversation.Prepared{}, noFile{path: path}
	case errors.Is(err, conversation.ErrNotImage), errors.Is(err, conversation.ErrNotFile), isTooBig(err):
		return conversation.Prepared{}, fmt.Errorf("%s %w", path, err)
	case err != nil:
		return conversation.Prepared{}, fmt.Errorf("reading %s: %w", path, err)
	}
	p, err := conversation.PrepareImage(a.shownName(path), data, a.limits)
	if err != nil {
		return conversation.Prepared{}, fmt.Errorf("%s %w", path, err)
	}
	p.Image.SourceSum = fileSum(data)
	return p, nil
}

func fileSum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (a *Attachments) Clipboard(ctx context.Context) (conversation.Prepared, error) {
	data, err := a.clipboard.ReadImage(ctx)
	if err != nil {
		return conversation.Prepared{}, err
	}
	if err := conversation.CheckImageFile(int64(len(data))); err != nil {
		return conversation.Prepared{}, fmt.Errorf("what you copied %w", err)
	}
	p, err := conversation.PrepareImage(clipboardName, data, a.limits)
	if err != nil {
		return conversation.Prepared{}, fmt.Errorf("the clipboard's image %w", err)
	}
	return p, nil
}

func (a *Attachments) InPrompt(prompt string) ([]conversation.Prepared, error) {
	return a.Named(domain.PromptImagePaths(prompt))
}

func (a *Attachments) Named(paths []string) ([]conversation.Prepared, error) {
	named, found, err := a.readAll(paths)
	if err != nil {
		return nil, err
	}
	for i := range found {
		found[i].Image.Path = named[i]
	}
	return found, nil
}

type namedPath struct {
	path  string
	name  string
	sum   string
	taken bool
}

func (a *Attachments) StillNamed(prompt string, images []conversation.Image) ([]string, []int) {
	var paths []namedPath
	for _, path := range domain.PromptImagePaths(prompt) {
		data, err := a.files.ReadImage(path)
		if !notAnImage(err) {
			paths = append(paths, namedPath{path: path, name: a.shownName(path), sum: fileSum(data)})
		}
	}
	covered := make([]bool, len(images))
	for _, covers := range []func(namedPath, conversation.Image) bool{
		func(p namedPath, img conversation.Image) bool { return p.path == img.Path && p.sum == img.SourceSum },
		func(p namedPath, img conversation.Image) bool { return p.name == img.Name && p.sum == img.SourceSum },
		func(p namedPath, img conversation.Image) bool { return p.path == img.Path },
	} {
		for i, img := range images {
			if covered[i] {
				continue
			}
			at := slices.IndexFunc(paths, func(p namedPath) bool { return !p.taken && covers(p, img) })
			if at >= 0 {
				paths[at].taken, covered[i] = true, true
			}
		}
	}
	var named []string
	for _, p := range paths {
		if p.taken {
			named = append(named, p.path)
		}
	}
	var gone []int
	for i := range images {
		if !covered[i] {
			gone = append(gone, i)
		}
	}
	return named, gone
}

func (a *Attachments) shownName(path string) string {
	return domain.HideKeysInProse(filepath.Base(path), a.keys())
}

func (a *Attachments) Dropped(text string) ([]conversation.Prepared, error) {
	paths, found, err := a.readDropped(text)
	if err != nil {
		return nil, err
	}
	for i := range found {
		if a.savedClipboard(paths[i]) {
			found[i].Image.Name = clipboardName
		}
	}
	return found, nil
}

func (a *Attachments) readDropped(text string) ([]string, []conversation.Prepared, error) {
	if paths, ok := domain.DroppedPaths(text); ok {
		_, found, err := a.readAll(paths)
		if err != nil || len(found) == len(paths) {
			return paths, found, err
		}
	}
	path, ok := domain.DroppedPath(text)
	if !ok {
		return nil, nil, nil
	}
	return a.readAll([]string{path})
}

func (a *Attachments) savedClipboard(path string) bool {
	if filepath.Dir(filepath.Clean(path)) != filepath.Clean(a.tempDir) {
		return false
	}
	return strings.Contains(strings.ToLower(filepath.Base(path)), clipboardName)
}

func (a *Attachments) readAll(paths []string) ([]string, []conversation.Prepared, error) {
	var read []string
	var found []conversation.Prepared
	for _, path := range paths {
		p, err := a.File(path)
		if notAnImage(err) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		read, found = append(read, path), append(found, p)
	}
	return read, found, nil
}

func (a *Attachments) Check(images []conversation.Image) error {
	if len(images) > a.limits.MaxCount {
		return fmt.Errorf("a prompt can attach at most %d images; this one has %d", a.limits.MaxCount, len(images))
	}
	total := 0
	for _, img := range images {
		total += len(img.Data)
	}
	if total > a.limits.MaxTotalBytes {
		return fmt.Errorf("the images of one prompt can add up to at most %s; these add up to %s", conversation.FormatSize(a.limits.MaxTotalBytes), conversation.FormatSize(total))
	}
	return nil
}

func isTooBig(err error) bool {
	_, ok := errors.AsType[conversation.ImageTooBigError](err)
	return ok
}

func notAnImage(err error) bool {
	return slices.ContainsFunc([]error{fs.ErrNotExist, fs.ErrPermission, conversation.ErrNotFile, conversation.ErrNotImage}, func(target error) bool {
		return errors.Is(err, target)
	})
}
