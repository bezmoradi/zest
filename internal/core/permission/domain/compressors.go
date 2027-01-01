package domain

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
)

const (
	unpackedArchive = ".tar"
	lrzUntar        = "lrzuntar"
)

type compressor struct {
	adds        string
	unpacks     bool
	keeps       bool
	namesPairs  bool
	outputKeeps bool
	pairKeeps   bool
	toScreen    bool
	fileEnds    bool
	removesWith []option
	reads       options
}

var (
	compressors = map[string]compressor{
		"brotli":     {adds: ".br", keeps: true, removesWith: []option{optScreen, optCheck}, reads: brotliOptions},
		"bunzip2":    {adds: ".bz2", unpacks: true, reads: bzipOptions},
		"bzip2":      {adds: ".bz2", reads: bzipOptions},
		"compress":   {adds: ".Z", reads: compressOptions},
		"gunzip":     {adds: ".gz", unpacks: true, reads: gzipOptions},
		"gzip":       {adds: ".gz", reads: gzipOptions},
		"lbunzip2":   {adds: ".bz2", unpacks: true, reads: bzipOptions},
		"lbzip2":     {adds: ".bz2", reads: bzipOptions},
		"lrunzip":    {adds: ".lrz", unpacks: true, keeps: true, removesWith: []option{optCheck}, reads: lrzipOptions},
		"lrz":        {adds: ".lrz", reads: lrzOptions},
		"lrzcat":     {adds: ".lrz", unpacks: true, keeps: true, toScreen: true, reads: lrzipOptions},
		"lrzip":      {adds: ".lrz", keeps: true, removesWith: []option{optCheck}, reads: lrzipOptions},
		lrzUntar:     {adds: ".lrz", unpacks: true, keeps: true, reads: lrzipOptions},
		"lunzip":     {adds: ".lz", unpacks: true, outputKeeps: true, reads: lzipOptions},
		"lz4":        {adds: ".lz4", keeps: true, namesPairs: true, removesWith: []option{optScreen}, reads: keeperOptions},
		"lzip":       {adds: ".lz", outputKeeps: true, reads: lzipOptions},
		"lzma":       {adds: ".lzma", reads: xzOptions},
		"lzop":       {adds: ".lzo", keeps: true, removesWith: []option{optScreen}, reads: lzopOptions},
		"p7zip":      {adds: sevenZipEnding, fileEnds: true, reads: p7zipOptions},
		"pbzip2":     {adds: ".bz2", reads: bzipOptions},
		"pigz":       {adds: ".gz", reads: pigzOptions},
		"pixz":       {adds: ".xz", namesPairs: true, pairKeeps: true, reads: pixzOptions},
		"plzip":      {adds: ".lz", outputKeeps: true, reads: lzipOptions},
		"pzstd":      {adds: ".zst", keeps: true, removesWith: []option{optScreen}, reads: pzstdOptions},
		"uncompress": {adds: ".Z", unpacks: true, reads: compressOptions},
		"unlz4":      {adds: ".lz4", unpacks: true, keeps: true, namesPairs: true, removesWith: []option{optScreen}, reads: keeperOptions},
		"unlzma":     {adds: ".lzma", unpacks: true, reads: xzOptions},
		"unpigz":     {adds: ".gz", unpacks: true, reads: pigzOptions},
		"unxz":       {adds: ".xz", unpacks: true, reads: xzOptions},
		"unzstd":     {adds: ".zst", unpacks: true, keeps: true, reads: keeperOptions},
		"xz":         {adds: ".xz", reads: xzOptions},
		"zstd":       {adds: ".zst", keeps: true, reads: keeperOptions},
		"zstdmt":     {adds: ".zst", keeps: true, reads: keeperOptions},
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
	bzipOptions = options{
		short: table(map[option][]byte{optCheck: []byte("t"), optKeeps: []byte("k"), optPacks: []byte("z"), optScreen: []byte("c"), optUnpacks: []byte("d"), optValue: []byte("n")}),
		long:  table(map[option][]string{optCheck: {"test"}, optKeeps: {"keep"}, optPacks: {"compress"}, optScreen: {"stdout"}, optUnpacks: {"decompress"}}),
	}
	compressOptions = options{
		short: table(map[option][]byte{optKeeps: []byte("k"), optRecurses: []byte("r"), optScreen: []byte("c"), optUnpacks: []byte("d"), optValue: []byte("b")}),
	}
	gzipOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("lt"), optKeeps: []byte("k"), optRecurses: []byte("r"), optScreen: []byte("c"), optStoredName: []byte("N"), optSuffix: []byte("S"), optUnpacks: []byte("d"), optValue: []byte("b"),
		}),
		long: table(gzipLong),
	}
	gzipLong = map[option][]string{
		optCheck: {"list", "test"}, optKeeps: {"keep"}, optRecurses: {"recursive"}, optScreen: {"stdout", "to-stdout"}, optStoredName: {"name"}, optSuffix: {"suffix"}, optUnpacks: {"decompress", "uncompress"},
		optValue: {"alias", "bits", "blocksize", "comment", "iterations", "maxsplits", "processes"},
	}
	keeperOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("t"), optMany: []byte("m"), optKeeps: []byte("k"), optPacks: []byte("z"), optRecurses: []byte("r"), optScreen: []byte("c"), optTarget: []byte("o"), optUnpacks: []byte("d"), optValue: []byte("D"),
			optAttached: []byte("BMTbei"),
		}),
		long: table(map[option][]string{
			optCheck: {"list", "test"}, optMany: {"multiple"}, optFolder: {"output-dir-flat", "output-dir-mirror"}, optKeeps: {"keep"}, optNamesFile: {"filelist"}, optPacks: {"compress"}, optRemoves: {"rm"}, optScreen: {"stdout", "to-stdout"},
			optUnpacks: {"decompress", "uncompress"}, optValue: {"patch-from"},
		}),
	}
	lrzOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("it"), optKeeps: []byte("k"), optRecurses: []byte("r"), optScreen: []byte("c"), optSuffix: []byte("S"), optTarget: []byte("o"), optFolder: []byte("O"), optUnpacks: []byte("d"), optValue: []byte("Nmpw"),
			optAttached: []byte("e"),
		}),
		long: table(map[option][]string{
			optCheck: {"info", "test"}, optFlag: {"keep-broken"}, optKeeps: {"keep"}, optRecurses: {"recursive"}, optScreen: {"stdout"}, optSuffix: {"suffix"}, optTarget: {"outfile"}, optFolder: {"outdir"}, optUnpacks: {"decompress"},
			optValue: {"maxram", "nice-level", "threads", "window"},
		}),
	}
	lrzipOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("it"), optRecurses: []byte("r"), optRemoves: []byte("D"), optSuffix: []byte("S"), optTarget: []byte("o"), optFolder: []byte("O"), optUnpacks: []byte("d"), optValue: []byte("LNmpw"),
			optAttached: []byte("e"),
		}),
		long: table(map[option][]string{
			optCheck: {"info", "test"}, optRecurses: {"recursive"}, optRemoves: {"delete"}, optSuffix: {"suffix"}, optTarget: {"outfile"}, optFolder: {"outdir"}, optUnpacks: {"decompress"},
			optValue: {"level", "maxram", "nice-level", "threads", "window"},
		}),
	}
	lzipOptions = options{
		short: table(map[option][]byte{optCheck: []byte("lt"), optKeeps: []byte("k"), optScreen: []byte("c"), optTarget: []byte("o"), optUnpacks: []byte("d"), optValue: []byte("BSbmns")}),
		long: table(map[option][]string{
			optCheck: {"list", "test"}, optKeeps: {"keep"}, optScreen: {"stdout"}, optTarget: {"output"}, optUnpacks: {"decompress"},
			optValue: {"data-size", "dictionary-size", "in-slots", "match-length", "member-size", "out-slots", "threads", "volume-size"},
		}),
	}
	lzopOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("lt"), optKeeps: []byte("k"), optRemoves: []byte("U"), optScreen: []byte("c"), optStoredName: []byte("N"), optSuffix: []byte("S"), optTarget: []byte("o"), optUnpacks: []byte("dx"), optAttached: []byte("p"),
		}),
		long: table(map[option][]string{
			optCheck: {"list", "test"}, optKeeps: {"keep"}, optRemoves: {"delete"}, optScreen: {"stdout"}, optStoredName: {"name"}, optSuffix: {"suffix"}, optTarget: {"output"}, optUnpacks: {"decompress", "extract"},
		}),
	}
	p7zipOptions = options{
		exact:  true,
		dashed: true,
		long: table(map[option][]string{
			optCheck: {"h", "help"}, optKeeps: {"k", "keep"}, optScreen: {"c", "stdout", "to-stdout"}, optUnpacks: {"d", "decompress", "uncompress"},
		}),
	}
	pigzOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("lt"), optKeeps: []byte("k"), optRecurses: []byte("r"), optScreen: []byte("c"), optStoredName: []byte("N"), optSuffix: []byte("S"), optUnpacks: []byte("d"), optValue: []byte("CJAIbp"),
		}),
		long: table(gzipLong),
	}
	pixzOptions = options{
		short: table(map[option][]byte{optCheck: []byte("l"), optKeeps: []byte("k"), optTarget: []byte("o"), optUnpacks: []byte("dx"), optValue: []byte("fipq")}),
	}
	pzstdOptions = options{
		short: table(map[option][]byte{
			optCheck: []byte("t"), optKeeps: []byte("k"), optRecurses: []byte("r"), optScreen: []byte("c"), optTarget: []byte("o"), optUnpacks: []byte("d"), optValue: []byte("p"),
		}),
		long: table(map[option][]string{optCheck: {"test"}, optKeeps: {"keep"}, optRemoves: {"rm"}, optScreen: {"stdout"}, optUnpacks: {"decompress"}, optValue: {"processes"}}),
	}
	xzOptions = options{
		short: table(map[option][]byte{optCheck: []byte("lt"), optKeeps: []byte("k"), optPacks: []byte("z"), optScreen: []byte("c"), optSuffix: []byte("S"), optUnpacks: []byte("d"), optValue: []byte("CFMT")}),
		long: table(map[option][]string{
			optCheck: {"list", "test"}, optKeeps: {"keep"}, optNamed: {"files", "files0"}, optPacks: {"compress"}, optScreen: {"stdout", "to-stdout"}, optSuffix: {"suffix"},
			optUnpacks: {"decompress", "uncompress"}, optValue: {"check", "format", "memlimit", "threads"},
		}),
	}
	strippedSuffixes = []string{".gz", "-gz", ".z", "-z", "_z", ".bz2", ".bz", ".xz", ".lzma", ".zst", ".lz4", ".br", ".lz", ".lzo", ".lrz", sevenZipEnding}
	archiveSuffixes  = []string{".tgz", ".taz", ".tbz", ".tbz2", ".txz", ".tlz", ".tzst", ".tlz4", ".tpxz", ".tzo"}
)

func (c compressor) given(args []string) arguments {
	if first := slices.IndexFunc(args, func(arg string) bool { return !strings.HasPrefix(opening(arg), "-") }); c.fileEnds && first >= 0 && !slices.Contains(args[:first], "--") {
		args = slices.Insert(slices.Clone(args), first, "--")
	}
	return c.reads.joinedArguments(args)
}

func (c compressor) writes(args []string) []string {
	given := c.given(args)
	if c.toScreen || given.has(optScreen) || checksOnly(given) {
		return nil
	}
	unpacks := c.unpacks
	for _, option := range given.options {
		unpacks = (unpacks || option.kind == optUnpacks) && option.kind != optPacks
	}
	folder, suffix := given.last(optFolder), given.last(optSuffix)
	files, out := c.filesOf(given)
	removes := c.removes(given) || given.has(optRecurses) && folder == "" && len(out) == 0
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

func checksOnly(given arguments) bool {
	return given.has(optCheck) && !given.has(optUnpacks) && !given.has(optPacks)
}

func (c compressor) filesOf(given arguments) (files, out []string) {
	files, out = given.operands, given.values(optTarget)
	if c.namesPairs && len(files) == 2 && !given.has(optMany) && !given.has(optRecurses) {
		return files[:1], files[1:]
	}
	return files, out
}

func (c compressor) removes(given arguments) bool {
	switch {
	case given.has(optScreen) && !slices.Contains(c.removesWith, optScreen), checksOnly(given) && !slices.Contains(c.removesWith, optCheck), c.outputKeeps && given.has(optTarget), c.pairKeeps && len(given.operands) == 2:
		return false
	}
	removes := !c.keeps
	for _, option := range given.options {
		removes = (removes || option.kind == optRemoves) && option.kind != optKeeps
	}
	return removes
}

func (c compressor) deletes(args []string) deletion {
	given := c.given(args)
	if !c.removes(given) {
		return deletion{}
	}
	files, _ := c.filesOf(given)
	files = slices.DeleteFunc(slices.Clone(files), func(file string) bool { return file == loneDash })
	return deletion{files: files, any: true, listed: given.has(optNamed) || given.has(optNamesFile)}
}

func (c compressor) movesInto(args []string) (into string, from []string) {
	given := c.given(args)
	if !c.removes(given) {
		return "", nil
	}
	if _, out := c.filesOf(given); len(out) > 0 {
		return out[len(out)-1], c.deletes(args).files
	}
	return given.last(optFolder), c.deletes(args).files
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

func (s Spot) packedAwayHold(name string, args []string, call Call) Hold {
	c := compressors[name]
	if hold := s.compressorHold(c, args, call); hold.Asks() {
		return hold
	}
	lost := c.deletes(args)
	if call.Args.Kind != InputNone && lost.any || lost.listed {
		if hold := s.listedHold(name, call); hold.Asks() {
			return hold
		}
		if hold := s.hold(HoldDeleteInput, call.shown(call.Words)); hold.Asks() {
			return hold
		}
	}
	if hold := s.deletes(lost.files, call, nil); hold.Asks() {
		return hold
	}
	return s.removedHold(lost.files, c.given(args).has(optRecurses), call)
}

func (s Spot) compressorHold(c compressor, args []string, call Call) Hold {
	written := c.writes(s.withFilesMatched(args, call))
	given := c.given(args)
	recurses := given.has(optRecurses)
	if hold := s.writesHold(slices.Values(written), call); hold.Asks() || !recurses && !given.has(optStoredName) && !Unread(given.last(optSuffix)) {
		return hold
	}
	for _, folder := range written {
		if Unread(folder) || len(s.foldersAt(folder, call)) == 0 {
			continue
		}
		if hold := s.aboveHold(folder, call); hold.Asks() {
			return hold
		}
		if !recurses {
			continue
		}
		for _, hidden := range s.hiddenIn(folder, nil, call) {
			if hold := s.writesHold(slices.Values([]string{writtenPath{folder: folder, name: hidden}.joined()}), call); hold.Asks() {
				return hold
			}
		}
	}
	return Hold{}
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
