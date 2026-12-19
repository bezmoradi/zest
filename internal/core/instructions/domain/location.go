package domain

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

const MaxBytes = 32 * 1024

var (
	MainNames         = []string{"AGENTS.md", "CLAUDE.md"}
	LocalNames        = []string{"AGENTS.local.md", "CLAUDE.local.md"}
	PersonalMainNames = MainNames[:1]
	PersonalLocalName = LocalNames[:1]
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

type Folder struct {
	Base     string
	Rel      string
	Personal bool
}

func (f Folder) File(name string) Location {
	return Location{Base: f.Base, Rel: path.Join(f.Rel, name)}
}

func (f Folder) Names(withLocal bool) [][]string {
	main, local := MainNames, LocalNames
	if f.Personal {
		main, local = PersonalMainNames, PersonalLocalName
	}
	if !withLocal {
		return [][]string{main}
	}
	return [][]string{main, local}
}

type Content struct {
	Data      []byte
	Truncated bool
	Real      string
}

func Chain(projectRoot, sessionRoot string) ([]Folder, error) {
	rel, err := filepath.Rel(projectRoot, sessionRoot)
	if err != nil || !filepath.IsAbs(projectRoot) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%s is not inside %s", sessionRoot, projectRoot)
	}
	var chain []Folder
	if rel != "." {
		chain = append(chain, Folder{Base: projectRoot, Rel: "."})
		parts := strings.Split(filepath.ToSlash(rel), "/")
		dir := ""
		for _, p := range parts[:len(parts)-1] {
			dir = path.Join(dir, p)
			chain = append(chain, Folder{Base: projectRoot, Rel: dir})
		}
	}
	return append(chain, SessionFolder(sessionRoot)), nil
}

func SessionFolder(sessionRoot string) Folder {
	return Folder{Base: sessionRoot, Rel: "."}
}

func PersonalFolder(home string) Folder {
	return Folder{Base: home, Rel: ".agents", Personal: true}
}
