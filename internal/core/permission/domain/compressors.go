package domain

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
)

const unpackedArchive = ".tar"

type compressor struct {
	adds       string
	unpacks    bool
	keeps      bool
	namesPairs bool
	reads      *options
}

var (
	compressors = map[string]compressor{
		"brotli":     {adds: ".br", keeps: true, reads: &brotliOptions},
		"bunzip2":    {adds: ".bz2", unpacks: true},
		"bzip2":      {adds: ".bz2"},
		"compress":   {adds: ".Z"},
		"gunzip":     {adds: ".gz", unpacks: true},
		"gzip":       {adds: ".gz"},
		"lz4":        {adds: ".lz4", keeps: true, namesPairs: true},
		"lzma":       {adds: ".lzma"},
		"pigz":       {adds: ".gz"},
		"uncompress": {adds: ".Z", unpacks: true},
		"unlz4":      {adds: ".lz4", unpacks: true, keeps: true, namesPairs: true},
		"unlzma":     {adds: ".lzma", unpacks: true},
		"unpigz":     {adds: ".gz", unpacks: true},
		"unxz":       {adds: ".xz", unpacks: true},
		"unzstd":     {adds: ".zst", unpacks: true, keeps: true},
		"xz":         {adds: ".xz"},
		"zstd":       {adds: ".zst", keeps: true},
		"zstdmt":     {adds: ".zst", keeps: true},
	}
	brotliOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("t"), optKeeps: []byte("k"), optRemoves: []byte("j"), optScreen: []byte("c"), optSuffix: []byte("S"), optTarget: []byte("o"), optUnpacks: []byte("d"), optValue: []byte("CDqw"),
		}),
		long: table(map[option][]string{
			optCheck: {"test"}, optKeeps: {"keep"}, optRemoves: {"rm"}, optScreen: {"stdout"}, optSuffix: {"suffix"}, optTarget: {"output"}, optUnpacks: {"decompress"},
			optValue: {"comment", "dictionary", "large_window", "lgwin", "quality"},
		}),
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
	keeperOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("t"), optEach: []byte("m"), optKeeps: []byte("k"), optPacks: []byte("z"), optRecurses: []byte("r"), optScreen: []byte("c"), optTarget: []byte("o"), optUnpacks: []byte("d"), optValue: []byte("D"),
			optAttached: []byte("BMTbei"),
		}),
		long: table(map[option][]string{
			optCheck: {"list", "test"}, optEach: {"multiple"}, optFolder: {"output-dir-flat", "output-dir-mirror"}, optKeeps: {"keep"}, optPacks: {"compress"}, optRemoves: {"rm"}, optScreen: {"stdout", "to-stdout"},
			optUnpacks: {"decompress", "uncompress"}, optValue: {"filelist", "patch-from"},
		}),
	}
	strippedSuffixes = []string{".gz", "-gz", ".z", "-z", "_z", ".bz2", ".bz", ".xz", ".lzma", ".zst", ".lz4", ".br"}
	archiveSuffixes  = []string{".tgz", ".taz", ".tbz", ".tbz2", ".txz", ".tlz", ".tzst", ".tlz4"}
)

func (c compressor) options() options {
	if c.reads != nil {
		return *c.reads
	}
	if c.keeps {
		return keeperOptions
	}
	return compressorOptions
}

func (c compressor) writes(args []string) []string {
	given := c.options().joinedArguments(args)
	if given.has(optScreen) || given.has(optCheck) && !given.has(optUnpacks) && !given.has(optPacks) {
		return nil
	}
	unpacks := c.unpacks
	for _, option := range given.options {
		unpacks = (unpacks || option.kind == optUnpacks) && option.kind != optPacks
	}
	removes := !given.has(optKeeps) || given.has(optRecurses)
	folder := given.last(optFolder)
	if c.keeps {
		removes = given.has(optRemoves) || given.has(optRecurses) && folder == "" && len(given.values(optTarget)) == 0
	}
	suffix := given.last(optSuffix)
	files, out := given.operands, given.values(optTarget)
	if c.namesPairs && len(files) == 2 && !given.has(optEach) && !given.has(optRecurses) {
		files, out = files[:1], files[1:]
	}
	if len(out) > 0 {
		if removes {
			out = append(slices.Clone(out), files...)
		}
		return out
	}
	for _, file := range files {
		switch {
		case file == loneDash:
		case unpacks:
			out = append(out, placed(unpackedName(file, suffix), folder))
			if (given.has(optStoredName) || Unread(suffix)) && !Unread(file) {
				out = append(out, filepath.Dir(file))
			}
			if removes {
				out = append(out, file)
			}
		case removes:
			out = append(out, file, placed(packedName(file, cmp.Or(suffix, c.adds)), folder))
		default:
			out = append(out, placed(packedName(file, cmp.Or(suffix, c.adds)), folder))
		}
	}
	return out
}

func placed(file, folder string) string {
	switch {
	case folder == "":
		return file
	case Unread(file) || Unread(folder):
		return folder
	}
	return filepath.Join(folder, filepath.Base(file))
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
	given := c.options().joinedArguments(args)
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
