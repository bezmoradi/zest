package domain

import (
	"path/filepath"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type InstructionFile struct {
	Path  string
	Bytes int
}

type Instructions struct {
	Block   string
	Files   []InstructionFile
	Bytes   int
	Notices []string
}

type InstructionsSent struct {
	Folders []string
	Files   []InstructionFile
	Block   string
}

func EnteredFolders(sessionRoot string, a permission.Action) []string {
	var dir string
	switch a.Kind {
	case permission.ActionRead, permission.ActionSearch:
		if a.Read.Location == permission.LocationOutside {
			return nil
		}
		dir = a.Read.Path
		if !a.Read.Dir {
			dir = filepath.Dir(dir)
		}
	case permission.ActionEdit:
		if a.Edit.Location == permission.LocationOutside {
			return nil
		}
		dir = filepath.Dir(a.Edit.Path)
	default:
		return nil
	}
	rel, err := filepath.Rel(sessionRoot, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	folders := make([]string, len(parts))
	for i := range parts {
		folders[i] = strings.Join(parts[:i+1], "/")
	}
	return folders
}
