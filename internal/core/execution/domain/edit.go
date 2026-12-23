package domain

import (
	"errors"
	"io/fs"
)

var ErrFileChanged = errors.New("the file changed after it was read")

type FileLocation struct {
	Root     string
	Path     string
	Inside   bool
	Rel      string
	Resolved string
}

type FileKind int

const (
	FileMissing FileKind = iota + 1
	FileRegular
	FileSymlink
	FileOther
)

const ByteOrderMark = "\ufeff"

type FileState struct {
	Kind       FileKind
	LinkTarget string
	Mode       fs.FileMode
	Size       int64
	TooLarge   bool
	Device     uint64
	Inode      uint64
	Links      uint64
	Group      uint32
	SHA256     string
	Content    []byte
}

func (s FileState) Same(o FileState) bool {
	if s.Kind != o.Kind {
		return false
	}
	if s.Kind != FileRegular {
		return s.Kind == FileMissing
	}
	return s.Mode == o.Mode && s.Device == o.Device && s.Inode == o.Inode && s.SHA256 == o.SHA256 && !s.TooLarge && !o.TooLarge
}

type EditPlan struct {
	Location FileLocation
	Expect   FileState
	Content  []byte
}

func (p EditPlan) Planned() bool {
	return p.Expect.Kind != 0
}
