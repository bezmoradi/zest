package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const maxFolders = 64

type Place struct {
	AfterCd bool
	Folders []string
	Lost    bool
}

func (p Place) Enter(targets ...string) Place {
	out := Place{AfterCd: true, Folders: slices.Clone(p.Folders), Lost: p.Lost}
	for _, target := range targets {
		if target == "" || Unread(target) {
			continue
		}
		bases := []string{""}
		if !filepath.IsAbs(target) {
			bases = append(bases, p.Folders...)
		}
		for _, base := range bases {
			folder := filepath.Join(base, target)
			if slices.Contains(out.Folders, folder) {
				continue
			}
			if len(out.Folders) == maxFolders {
				out.Lost = true
				return out
			}
			out.Folders = append(out.Folders, folder)
		}
	}
	return out
}

func (p Place) Knows(target string) bool {
	return p.AfterCd && target != "" && slices.Contains(p.Folders, filepath.Join("", target))
}

func (p Place) Key() string {
	switch {
	case !p.AfterCd:
		return ""
	case p.Lost:
		return "/\x00" + strings.Join(p.Folders, "\x00")
	}
	return "\x00" + strings.Join(p.Folders, "\x00")
}

func (p Place) paths(root, written string) []string {
	if filepath.IsAbs(written) {
		return []string{filepath.Clean(written)}
	}
	out := []string{filepath.Join(root, written)}
	if !p.AfterCd {
		return out
	}
	for _, folder := range p.Folders {
		path := filepath.Join(folder, written)
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		out = append(out, path)
	}
	return out
}
