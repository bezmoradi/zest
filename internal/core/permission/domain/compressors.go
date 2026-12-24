package domain

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
)

const unpackedArchive = ".tar"

type compressor struct {
	adds    string
	unpacks bool
}

var (
	compressors = map[string]compressor{
		"bunzip2": {adds: ".bz2", unpacks: true},
		"bzip2":   {adds: ".bz2"},
		"gunzip":  {adds: ".gz", unpacks: true},
		"gzip":    {adds: ".gz"},
		"unxz":    {adds: ".xz", unpacks: true},
		"xz":      {adds: ".xz"},
	}
	compressorOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("lt"), optKeeps: []byte("k"), optPacks: []byte("z"), optRecurses: []byte("r"), optScreen: []byte("c"), optStoredName: []byte("N"), optSuffix: []byte("S"), optUnpacks: []byte("d"),
			optValue: []byte("CFMTb"),
		}),
		long: table(map[option][]string{
			optCheck: {"list", "test"}, optKeeps: {"keep"}, optPacks: {"compress"}, optRecurses: {"recursive"}, optScreen: {"stdout", "to-stdout"}, optStoredName: {"name"}, optSuffix: {"suffix"},
			optUnpacks: {"decompress", "uncompress"}, optValue: {"check", "format", "memlimit", "threads"},
		}),
	}
	strippedSuffixes = []string{".gz", "-gz", ".z", "-z", "_z", ".bz2", ".bz", ".xz", ".lzma"}
	archiveSuffixes  = []string{".tgz", ".taz", ".tbz", ".tbz2", ".txz", ".tlz"}
)

func (c compressor) writes(args []string) []string {
	given := compressorOptions.joinedArguments(args)
	if given.has(optScreen) || given.has(optCheck) && !given.has(optUnpacks) && !given.has(optPacks) {
		return nil
	}
	unpacks := c.unpacks
	for _, option := range given.options {
		unpacks = (unpacks || option.kind == optUnpacks) && option.kind != optPacks
	}
	removes := !given.has(optKeeps) || given.has(optRecurses)
	suffix := given.last(optSuffix)
	var out []string
	for _, file := range given.operands {
		switch {
		case file == loneDash:
		case unpacks:
			out = append(out, unpackedName(file, suffix))
			if (given.has(optStoredName) || Unread(suffix)) && !Unread(file) {
				out = append(out, filepath.Dir(file))
			}
			if removes {
				out = append(out, file)
			}
		case removes:
			out = append(out, file, packedName(file, cmp.Or(suffix, c.adds)))
		default:
			out = append(out, packedName(file, cmp.Or(suffix, c.adds)))
		}
	}
	return out
}

func packedName(file, suffix string) string {
	if Unread(file) || Unread(suffix) || strings.Contains(file, foundPath) {
		return file
	}
	return file + suffix
}

func unpackedName(file, suffix string) string {
	written := strings.TrimRight(Written(file), `"'`)
	quotes := Written(file)[len(written):]
	name := written
	if suffix != "" && !Unread(suffix) {
		name = strings.TrimSuffix(written, suffix)
	}
	if at := endsWithOne(written, strippedSuffixes); name == written && at > 0 {
		name = written[:at]
	}
	if at := endsWithOne(written, archiveSuffixes); name == written && at > 0 {
		name = written[:at] + unpackedArchive
	}
	if Unread(file) {
		return UnreadWord(name + quotes)
	}
	return name + quotes
}

func endsWithOne(name string, suffixes []string) int {
	for _, suffix := range suffixes {
		if at := len(name) - len(suffix); at > 0 && strings.EqualFold(name[at:], suffix) {
			return at
		}
	}
	return 0
}

func (s Spot) compressorHold(c compressor, args []string, call Call) string {
	written := c.writes(s.withFilesMatched(args, call))
	given := compressorOptions.joinedArguments(args)
	recurses := given.has(optRecurses)
	if hold := s.writesHold(slices.Values(written), call); hold != "" || !recurses && !given.has(optStoredName) && !Unread(given.last(optSuffix)) {
		return hold
	}
	for _, folder := range written {
		if Unread(folder) || len(s.foldersAt(folder, call)) == 0 {
			continue
		}
		if s.aboveHome(folder, call) {
			return HoldOn(HoldMayWriteHome, Tilde(folder, s.Places.Home))
		}
		if !recurses {
			continue
		}
		for _, hidden := range s.hiddenIn(folder, nil, call) {
			if hold := s.writesHold(slices.Values([]string{writtenPath{folder: folder, name: hidden}.joined()}), call); hold != "" {
				return hold
			}
		}
	}
	return ""
}

func (s Spot) withFilesMatched(args []string, call Call) []string {
	var out []string
	for _, arg := range args {
		if _, pattern := call.Patterns[arg]; !pattern || Unread(arg) || call.AfterCd && !filepath.IsAbs(arg) {
			out = append(out, arg)
			continue
		}
		found, whole := s.matches(s.absolute(arg), call.Globs)
		if !whole || len(found) < 2 || !s.Effort.Spend(len(found)) {
			out = append(out, arg)
			continue
		}
		for _, path := range found[1:] {
			if rel, err := filepath.Rel(s.Root, path); err == nil && !filepath.IsAbs(arg) {
				path = rel
			}
			out = append(out, path)
		}
	}
	return out
}
