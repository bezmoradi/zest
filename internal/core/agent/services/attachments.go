package services

import (
	"bytes"
	"context"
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
	keys      []string
}

type noFile struct{ path string }

func (e noFile) Error() string { return e.path + ": no such file" }

func (e noFile) Unwrap() error { return fs.ErrNotExist }

func NewAttachments(files ports.ImageFiles, clipboard ports.Clipboard, limits conversation.ImageLimits, tempDir string, hiddenKeys []string) *Attachments {
	return &Attachments{files: files, clipboard: clipboard, limits: limits, tempDir: tempDir, keys: hiddenKeys}
}

func (a *Attachments) File(path string) (conversation.Prepared, error) {
	data, err := a.files.ReadImage(path, conversation.MaxImageFileBytes)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return conversation.Prepared{}, noFile{path: path}
	case errors.Is(err, conversation.ErrNotImage), errors.Is(err, conversation.ErrNotFile), errors.Is(err, conversation.ErrFileTooBig):
		return conversation.Prepared{}, fmt.Errorf("%s %w", path, err)
	case err != nil:
		return conversation.Prepared{}, fmt.Errorf("reading %s: %w", path, err)
	}
	p, err := conversation.PrepareImage(a.shownName(path), data, a.limits)
	if err != nil {
		return conversation.Prepared{}, fmt.Errorf("%s %w", path, err)
	}
	return p, nil
}

func (a *Attachments) Clipboard(ctx context.Context) (conversation.Prepared, error) {
	data, err := a.clipboard.ReadImage(ctx)
	if err != nil {
		return conversation.Prepared{}, err
	}
	p, err := conversation.PrepareImage(clipboardName, data, a.limits)
	if err != nil {
		return conversation.Prepared{}, fmt.Errorf("the clipboard's image %w", err)
	}
	return p, nil
}

func (a *Attachments) InPrompt(prompt string) ([]conversation.Prepared, error) {
	return a.readAll(domain.PromptImagePaths(prompt))
}

type namedPath struct {
	name  string
	data  []byte
	there bool
}

func (a *Attachments) NotNamed(prompt string, images []conversation.Image) []int {
	var paths []namedPath
	for _, path := range domain.PromptImagePaths(prompt) {
		data, err := a.files.ReadImage(path, conversation.MaxImageFileBytes)
		paths = append(paths, namedPath{name: a.shownName(path), data: data, there: !notAnImage(err)})
	}
	named, sent := map[string]int{}, map[string]int{}
	for _, p := range paths {
		named[p.name]++
	}
	for _, img := range images {
		sent[img.Name]++
	}
	var left []int
	for i, img := range images {
		at := -1
		if shared := named[img.Name] > 1 || sent[img.Name] > 1; shared {
			at = slices.IndexFunc(paths, func(p namedPath) bool { return a.holds(p, img) })
		}
		if at < 0 {
			left = append(left, i)
			continue
		}
		paths = slices.Delete(paths, at, at+1)
	}
	var notNamed []int
	for _, i := range slices.Backward(left) {
		at := lastNamed(paths, images[i].Name)
		if at < 0 || !paths[at].there {
			notNamed = append(notNamed, i)
		}
		if at >= 0 {
			paths = slices.Delete(paths, at, at+1)
		}
	}
	slices.Reverse(notNamed)
	return notNamed
}

func lastNamed(paths []namedPath, name string) int {
	for i, p := range slices.Backward(paths) {
		if p.name == name {
			return i
		}
	}
	return -1
}

func (a *Attachments) holds(p namedPath, img conversation.Image) bool {
	if !p.there || p.name != img.Name {
		return false
	}
	if bytes.Equal(p.data, img.Data) {
		return true
	}
	prepared, err := conversation.PrepareImage(p.name, p.data, a.limits)
	return err == nil && bytes.Equal(prepared.Image.Data, img.Data)
}

func (a *Attachments) shownName(path string) string {
	return domain.HideKeysInProse(filepath.Base(path), a.keys)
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
		found, err := a.readAll(paths)
		if err != nil || len(found) == len(paths) {
			return paths, found, err
		}
	}
	path, ok := domain.DroppedPath(text)
	if !ok {
		return nil, nil, nil
	}
	found, err := a.readAll([]string{path})
	return []string{path}, found, err
}

func (a *Attachments) savedClipboard(path string) bool {
	if filepath.Dir(filepath.Clean(path)) != filepath.Clean(a.tempDir) {
		return false
	}
	return strings.Contains(strings.ToLower(filepath.Base(path)), clipboardName)
}

func (a *Attachments) readAll(paths []string) ([]conversation.Prepared, error) {
	var found []conversation.Prepared
	for _, path := range paths {
		p, err := a.File(path)
		if notAnImage(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found = append(found, p)
	}
	return found, nil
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

func notAnImage(err error) bool {
	return slices.ContainsFunc([]error{fs.ErrNotExist, fs.ErrPermission, conversation.ErrNotFile, conversation.ErrNotImage}, func(target error) bool {
		return errors.Is(err, target)
	})
}
