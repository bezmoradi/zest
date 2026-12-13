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
	ErrSecretName = errors.New("it has a secret-looking name, or leads to a file that has one, so Zest doesn't send it to the model")
	ErrZestFolder = errors.New("it is in Zest's own config and state folders, or leads there, so Zest doesn't send it to the model")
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
	Real      string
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

func PersonalLocation(home string) Location {
	return Location{Base: home, Rel: ".agents/" + FileName}
}
