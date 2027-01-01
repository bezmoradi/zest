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
	Guessed bool
	Astray  bool
	Unseen  bool
}

func (p Place) Enter(targets ...string) Place {
	return p.entered(func(folder, below string) []string { return []string{filepath.Join(folder, below)} }, targets)
}

func (p Place) entersAsWritten(targets ...string) Place {
	return p.entered(joinedWays, targets)
}

func (p Place) entered(ways func(folder, below string) []string, targets []string) Place {
	out := Place{AfterCd: true, Folders: slices.Clone(p.Folders), Lost: p.Lost, Guessed: p.Guessed, Astray: p.Astray || len(targets) == 0, Unseen: p.Unseen}
	for _, target := range targets {
		out.Astray = out.Astray || target == "" || Unread(target) || climbs(target)
		if target == "" || Unread(target) {
			continue
		}
		bases := []string{""}
		if !filepath.IsAbs(target) {
			bases = append(bases, p.Folders...)
		}
		for _, base := range bases {
			for _, folder := range ways(base, target) {
				if !out.adds(folder) {
					return out
				}
			}
		}
	}
	return out
}

func (p *Place) adds(folder string) bool {
	switch {
	case slices.Contains(p.Folders, folder):
	case len(p.Folders) == maxFolders:
		p.Lost = true
	default:
		p.Folders = append(p.Folders, folder)
	}
	return !p.Lost
}

func (p Place) EnterReal(effort *Effort, root, target string, madeLinks bool, realPath func(path string) (string, bool)) Place {
	out := p.Enter(target)
	if target == "" || Unread(target) {
		out.Unseen = out.Unseen || target != ""
		return out
	}
	for _, whole := range p.paths(root, target) {
		if !climbsBack(whole) {
			continue
		}
		ways := []string{whole}
		if !madeLinks {
			ways = climb(whole, effort, func(path string) []string {
				if real, ok := realPath(path); ok {
					return []string{real}
				}
				return []string{path}
			}, func(string) []string { return nil })
		}
		for _, way := range ways {
			if !out.adds(way) {
				return out
			}
		}
	}
	return out
}

func (p Place) Knows(target string) bool {
	return p.AfterCd && target != "" && slices.Contains(p.Folders, filepath.Join("", target))
}

func (p Place) Key() string {
	if !p.AfterCd {
		return ""
	}
	key := "\x00" + strings.Join(p.Folders, "\x00")
	if p.Lost {
		key = "/" + key
	}
	if p.Guessed {
		key = "?" + key
	}
	if p.Astray {
		key = "!" + key
	}
	if p.Unseen {
		key = "~" + key
	}
	return key
}

func joinedWays(folder, below string) []string {
	joined, whole := filepath.Join(folder, below), below
	if folder != "" && !filepath.IsAbs(below) {
		whole = folder + "/" + below
	}
	if !climbsBack(whole) {
		return []string{joined}
	}
	return []string{joined, whole}
}

func climbsBack(path string) bool {
	entered := false
	for part := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		switch part {
		case "", currentFolder:
		case "..":
			if entered {
				return true
			}
		default:
			entered = true
		}
	}
	return false
}

func (p Place) paths(root, written string) []string {
	if filepath.IsAbs(written) {
		return joinedWays("", written)
	}
	out := joinedWays(root, written)
	if !p.AfterCd {
		return out
	}
	for _, folder := range p.Folders {
		if !filepath.IsAbs(folder) {
			folder = root + "/" + folder
		}
		out = append(out, joinedWays(folder, written)...)
	}
	return out
}

func (s Spot) paths(place Place, written string) []string {
	var out []string
	for _, path := range place.paths(s.Root, written) {
		if climbsBack(path) {
			out = append(out, s.climbed(path)...)
			continue
		}
		out = append(out, path)
	}
	return out
}

func (s Spot) climbed(path string) []string {
	if s.onDisk == nil {
		return nil
	}
	return climb(path, s.Effort, func(path string) []string {
		places, _ := s.reaches(path, true)
		return append(places, s.throughCarried(path)...)
	}, func(pattern string) []string {
		if s.Expand == nil {
			return nil
		}
		found, _ := s.Expand(pattern, GlobSettings{Hidden: true}, s.Effort)
		return found
	})
}

func climb(path string, effort *Effort, leadsTo func(string) []string, expand func(pattern string) []string) []string {
	parts := strings.Split(filepath.ToSlash(path), "/")
	fronts, below := []string{"/"}, ""
	for _, part := range parts {
		if part != ".." {
			below += "/" + part
			continue
		}
		var up []string
		for _, front := range fronts {
			at := filepath.Join(front, below)
			ways := []string{at}
			if strings.ContainsAny(below, GlobChars) {
				ways = append(ways, expand(at)...)
			}
			for _, way := range ways {
				if !effort.Spend(1 + len(way)/pathBytesPerStep) {
					return nil
				}
				for _, place := range leadsTo(way) {
					up = append(up, filepath.Dir(place))
				}
			}
		}
		slices.Sort(up)
		fronts, below = slices.Compact(up), ""
	}
	plain := filepath.Clean(path)
	known := append(leadsTo(plain), plain)
	var out []string
	for _, front := range fronts {
		if at := filepath.Join(front, below); !slices.Contains(known, at) {
			out = append(out, at)
		}
	}
	return out
}
