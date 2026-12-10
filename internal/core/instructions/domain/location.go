package domain

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

const (
	FileName = "AGENTS.md"
	MaxBytes = 32 * 1024
)

var (
	ErrNotFound   = errors.New("no such file")
	ErrOutside    = errors.New("it is a symbolic link that leads outside the folder it is read from, or an absolute one")
	ErrNotRegular = errors.New("it is not a regular file")
	ErrHardLinked = errors.New("it has more than one hard link, so it may be a file from outside the project")
)

type Location struct {
	Base string
	Rel  string
}

func (l Location) Path() string {
	return filepath.Join(l.Base, filepath.FromSlash(l.Rel))
}

type Content struct {
	Data      []byte
	Truncated bool
}

func Chain(projectRoot, sessionRoot string) ([]Location, error) {
	rel, err := filepath.Rel(projectRoot, sessionRoot)
	if err != nil || !filepath.IsAbs(projectRoot) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%s is not inside %s", sessionRoot, projectRoot)
	}
	var chain []Location
	if rel != "." {
		chain = append(chain, Location{Base: projectRoot, Rel: FileName})
		parts := strings.Split(filepath.ToSlash(rel), "/")
		dir := ""
		for _, p := range parts[:len(parts)-1] {
			dir = path.Join(dir, p)
			chain = append(chain, Location{Base: projectRoot, Rel: path.Join(dir, FileName)})
		}
	}
	return append(chain, Location{Base: sessionRoot, Rel: FileName}), nil
}
