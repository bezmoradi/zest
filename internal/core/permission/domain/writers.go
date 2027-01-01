package domain

import (
	"cmp"
	"iter"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	rsyncValues   = "BMTe@"
	currentFolder = "."
	cpioProgram   = "cpio"
	dittoProgram  = "ditto"
	paxProgram    = "pax"

	plutilScreenFormat = "raw"
)

var (
	copyLong = map[option][]string{
		optFlag: {
			"archive", "attributes-only", "backup", "context", "copy-contents", "debug", "dereference", "directory", "exchange", "force", "interactive", "keep-directory-symlink", "link", "logical",
			"no-clobber", "no-copy", "no-dereference", "no-target-directory", "one-file-system", "physical", "preserve", "recursive", "reflink", "relative", "remove-destination",
			"strip-trailing-slashes", "symbolic", "symbolic-link", "update", "verbose",
		},
		optValue:      {"no-preserve", "sparse", "suffix"},
		optTarget:     {"target-directory"},
		optWholePaths: {"parents"},
	}
	moveOptions = options{
		short: table(map[option][]byte{optValue: []byte("S"), optTarget: []byte("t")}),
		long:  table(copyLong),
	}
	copyOptions = options{
		short: table(map[option][]byte{optTarget: []byte("t")}),
		long:  table(copyLong),
	}
	installLong = map[option][]string{
		optFlag:   {"backup", "compare", "context", "debug", "no-target-directory", "preserve-context", "preserve-timestamps", "strip", "verbose"},
		optValue:  {"group", "mode", "owner", "strip-program", "suffix"},
		optTarget: {"target-directory"},
		optMakes:  {"directory"},
	}
	installOptions = options{
		short: table(map[option][]byte{optValue: []byte("gmol"), optTarget: []byte("t"), optMakes: []byte("d")}),
		long:  table(installLong),
	}
	installSuffixOptions = options{
		short: table(map[option][]byte{optValue: []byte("Sgmol"), optTarget: []byte("t"), optMakes: []byte("d")}),
		long:  table(installLong),
	}
	shredOptions = options{
		short: table(map[option][]byte{optValue: []byte(shredValues)}),
		long:  table(map[option][]string{optFlag: {"exact", "force", "remove", "verbose", "zero"}, optValue: {"iterations", "random-source", "size"}}),
	}
	truncateOptions = options{
		short: table(map[option][]byte{optValue: []byte("rs")}),
		long:  table(map[option][]string{optFlag: {"io-blocks", "no-create"}, optValue: {"reference", "size"}}),
	}
	rsyncOptions = options{
		exact: true,
		short: table(map[option][]byte{optValue: []byte("BMTef@"), optCheck: []byte("n"), optWholePaths: []byte("R")}),
		long: table(map[option][]string{
			optCheck: {"dry-run"},
			optValue: {
				"address", "backup-dir", "block-size", "bwlimit", "checksum-choice", "checksum-seed", "chmod", "chown", "compare-dest", "compress-choice", "compress-level", "contimeout", "copy-as",
				"copy-dest", "debug", "early-input", "exclude", "exclude-from", "filter", "groupmap", "iconv", "include", "include-from", "info", "link-dest", "log-file",
				"log-file-format", "max-alloc", "max-delete", "max-size", "min-size", "modify-window", "only-write-batch", "out-format", "outbuf", "partial-dir", "password-file", "port",
				"protocol", "read-batch", "remote-option", "rsh", "rsync-path", "skip-compress", "sockopts", "stop-after", "stop-at", "suffix", "temp-dir", "timeout", "usermap", "write-batch",
			},
			optWholePaths: {"relative"},
			optNamesFile:  {"files-from"},
			optSources:    {"remove-sent-files", "remove-source-files"},
			optExtras:     {"del", "delete", "delete-after", "delete-before", "delete-delay", "delete-during", "delete-excluded", "delete-missing-args"},
		}),
	}
	curlOptions = options{
		short: table(map[option][]byte{optValue: []byte("AbCdeEFHKmPQrtTuUwxXyYz"), optTarget: []byte("o"), optMakes: []byte("O"), optRecords: []byte("cD")}),
		long: table(map[option][]string{
			optFlag:   {"head", "netrc"},
			optTarget: {"output"},
			optFolder: {"output-dir"},
			optMakes:  {"remote-name", "remote-name-all"},
			optRecords: {
				"alt-svc", "cookie-jar", "dump-header", "etag-save", "hsts", "libcurl", "stderr", "trace", "trace-ascii",
			},
			optValue: {
				"cacert", "capath", "cert", "ciphers", "config", "connect-timeout", "connect-to", "continue-at", "cookie", "data", "data-ascii", "data-binary", "data-raw",
				"data-urlencode", "form", "form-string", "header", "interface", "json", "key", "limit-rate", "max-filesize", "max-redirs", "max-time", "netrc-file", "noproxy",
				"oauth2-bearer", "pass", "proxy", "proxy-header", "proxy-user", "quote", "range", "referer", "request", "resolve", "retry", "retry-delay", "retry-max-time", "speed-limit",
				"speed-time", "time-cond", "unix-socket", "upload-file", "url", "url-query", "user", "user-agent", "write-out",
			},
		}),
	}
	wgetOptions = options{
		short: table(map[option][]byte{optValue: []byte("ABDeGiIlQRtTUwX"), optTarget: []byte("O"), optFolder: []byte("P"), optRecords: []byte("ao")}),
		long: table(map[option][]string{
			optTarget: {"output-document"},
			optFolder: {"directory-prefix"},
			optRecords: {
				"append-output", "hsts-file", "output-file", "rejected-log", "save-cookies", "warc-file",
			},
			optValue: {
				"accept", "base", "body-data", "body-file", "ca-certificate", "certificate", "config", "connect-timeout", "cut-dirs", "dns-timeout", "domains", "exclude-directories",
				"exclude-domains", "execute", "header", "http-password", "http-user", "include-directories", "input-file", "level", "limit-rate", "load-cookies", "method", "password",
				"post-data", "post-file", "private-key", "quota", "read-timeout", "referer", "reject", "timeout", "tries", "user", "user-agent", "wait", "waitretry",
			},
		}),
	}
	tarLong = table(map[option][]string{
		optCheck:     {"to-stdout"},
		optMakes:     {"extract", "get"},
		optFolder:    {"cd", "directory"},
		optPacks:     {"append", "create", "update"},
		optSources:   {"remove-files"},
		optAdds:      {"add-file"},
		optNamesFile: {"files-from"},
		optTarget:    {"file"},
		optTopFolder: {"one-top-level"},
		optValue: {
			"after-date", "block-size", "blocking-factor", "checkpoint-action", "exclude", "exclude-from", "exclude-ignore", "exclude-ignore-recursive", "exclude-tag",
			"exclude-tag-all", "exclude-tag-under", "format", "gid", "gname", "group", "group-map", "hole-detection", "include", "index-file", "info-script", "label", "level",
			"listed-incremental", "mode", "mtime", "new-volume-script", "newer", "newer-mtime", "newer-mtime-than", "newer-than", "no-quote-chars", "older", "older-mtime",
			"older-mtime-than", "older-than", "options", "owner", "owner-map", "passphrase", "pax-option", "quote-chars", "quoting-style", "record-size", "rmt-command", "rsh-command",
			"sort", "sparse-version", "starting-file", "strip-components", "suffix", "tape-length", "to-command", "transform", "uid", "uname", "use-compress-program", "volno-file",
			"warning", "xattrs-exclude", "xattrs-include", "xform",
		},
	})
	tarOptions = options{
		short: table(map[option][]byte{optValue: []byte("FHIKLNVXbg"), optNamesFile: []byte("T"), optFolder: []byte("C"), optMakes: []byte("x"), optPacks: []byte("cru"), optTarget: []byte("f"), optCheck: []byte("O")}),
		long:  tarLong,
	}
	bsdTarOptions = options{
		short: table(map[option][]byte{optValue: []byte("Xbs"), optNamesFile: []byte("IT"), optFolder: []byte("C"), optMakes: []byte("x"), optPacks: []byte("cru"), optTarget: []byte("f"), optCheck: []byte("O")}),
		long:  tarLong,
	}
	sortOptions = options{
		short: table(map[option][]byte{optValue: []byte("kStT"), optTarget: []byte("o")}),
		long: table(map[option][]string{
			optTarget: {"output"},
			optValue:  {"batch-size", "buffer-size", "compress-program", "field-separator", "files0-from", "key", "parallel", "random-source", "temporary-directory"},
		}),
	}
	touchOptions = options{
		short: table(map[option][]byte{optValue: []byte("Adrt")}),
		long:  table(map[option][]string{optValue: {"date", "reference", "time"}}),
	}
	unzipOptions = options{
		short: table(map[option][]byte{optValue: []byte("P"), optFolder: []byte("d"), optCheck: []byte("Zclptvz")}),
	}
	unzipWrites = options{
		short: table(map[option][]byte{optValue: []byte("P"), optFolder: []byte("d")}),
	}
	patchOptions = options{
		short: table(map[option][]byte{optValue: []byte("BDFVYgipxz"), optFolder: []byte("d"), optTarget: []byte("o"), optRecords: []byte("r"), optCheck: []byte("C")}),
		long: table(map[option][]string{
			optCheck:   {"check", "dry-run"},
			optFolder:  {"directory"},
			optTarget:  {"output"},
			optRecords: {"reject-file"},
			optValue:   {"basename-prefix", "fuzz", "get", "ifdef", "input", "prefix", "quoting-style", "read-only", "reject-format", "strip", "suffix", "version-control"},
		}),
	}
	dittoOptions = options{
		short: table(map[option][]byte{optMakes: []byte("x"), optPacks: []byte("c")}),
		long:  table(map[option][]string{optRecords: {"outBom"}, optValue: {"arch", "bom", "lang", "zlibCompressionLevel"}}),

		dashedNames: []string{"arch", "bom", "lang", "outBom", "rsrc", "rsrcFork"},
	}
	paxOptions = options{
		short: table(map[option][]byte{optValue: []byte("bopsxBEGTU"), optTarget: []byte("f"), optMakes: []byte("r"), optPacks: []byte("w")}),
	}
	cpioOptions = options{
		short: table(map[option][]byte{
			optValue: []byte("CEHIMRWf"), optFolder: []byte("D"), optTarget: []byte("OF"), optMakes: []byte("i"), optPacks: []byte("o"), optPasses: []byte("p"), optCheck: []byte("t"),
		}),
		long: table(map[option][]string{
			optCheck:  {"list", "to-stdout"},
			optFolder: {"directory"},
			optMakes:  {"extract"},
			optPacks:  {"create"},
			optPasses: {"pass-through"},
			optTarget: {"file"},
			optValue:  {"block-size", "format", "io-size", "message", "owner", "passphrase", "pattern-file", "rsh-command", "warning"},
		}),
	}
	plutilOptions = options{
		exact:  true,
		dashed: true,
		long: table(map[option][]string{
			optRewrites: {"convert", "create", "extract", "insert", "remove", "replace"},
			optTarget:   {"o"},
			optValue:    {"bool", "data", "date", "e", "expect", "float", "integer", "json", "string", "type", "xml"},
		}),
	}
	base64Options = options{
		short: table(map[option][]byte{optValue: []byte("biw"), optTarget: []byte("o")}),
		long:  table(map[option][]string{optTarget: {"output"}, optValue: {"break", "input", "wrap"}}),
	}
	opensslOptions = options{
		exact:  true,
		dashed: true,
		long:   table(map[option][]string{optTarget: {"keyout", "out"}}),
	}
	scpOptions = options{short: table(map[option][]byte{optValue: []byte("DFJPSXcilo")})}
	gpgOptions = options{
		short: table(map[option][]byte{optTarget: []byte("o"), optValue: []byte("FNRfruz")}),
		long: table(map[option][]string{
			optTarget:  {"output"},
			optRecords: {"attribute-file", "log-file", "logger-file", "status-file"},
			optValue:   {"default-key", "homedir", "local-user", "passphrase", "passphrase-file", "recipient", "recipient-file"},
		}),
	}
	shufOptions = options{
		short: table(map[option][]byte{optTarget: []byte("o"), optValue: []byte("in")}),
		long:  table(map[option][]string{optTarget: {"output"}, optValue: {"head-count", "input-range", "random-source"}}),
	}
	straceOptions     = options{short: table(map[option][]byte{optTarget: []byte("o"), optValue: []byte("EIOPSUXabepsu")}), long: map[string]option{"output": optTarget}}
	timeOptions       = options{short: table(map[option][]byte{optTarget: []byte("o"), optValue: []byte("f")}), long: table(map[option][]string{optTarget: {"output"}, optValue: {"format"}})}
	typescriptOptions = options{
		short: table(map[option][]byte{optTarget: []byte("BIOT"), optValue: []byte("Ecmot")}),
		long: table(map[option][]string{
			optTarget: {"log-in", "log-io", "log-out", "log-timing"},
			optValue:  {"command", "echo", "logging-format", "output-limit"},
		}),
	}
	sqliteOptions = options{
		exact:  true,
		dashed: true,
		long: table(map[option][]string{
			optCheck: {"readonly"},
			optCode:  {"cmd"},
			optPair:  {"lookaside", "pagecache"},
			optValue: {"alg", "escape", "heap", "hexkey", "init", "key", "maxsize", "mmap", "newline", "nonce", "nullvalue", "screenwidth", "separator", "textkey", "vfs"},
		}),
	}
	compilerOptions = options{
		short: table(map[option][]byte{optValue: []byte("DFILTUXilx"), optAttached: []byte("MWadfm"), optTarget: []byte("o"), optCheck: []byte("E")}),
		long:  table(map[option][]string{optTarget: {"output"}, optRecords: {"MF", "MJ"}, optCheck: {"fsyntax-only"}}),

		dashedNames: []string{"MF", "MJ", "fsyntax-only"},
	}
	goTestFiles = []string{"coverprofile", "outputdir", "trace", "test.coverprofile", "test.outputdir", "test.trace"}
	goProfiles  = []string{"blockprofile", "cpuprofile", "memprofile", "mutexprofile", "test.blockprofile", "test.cpuprofile", "test.memprofile", "test.mutexprofile"}
	goOptions   = options{
		exact:  true,
		dashed: true,
		long:   table(map[option][]string{optFolder: {"C"}, optTarget: {"o"}, optRecords: goTestFiles, optProfiles: goProfiles, optMakes: {"c"}}),
	}
	splitOptions = options{
		short: table(map[option][]byte{optValue: []byte("Cablnpt")}),
		long:  table(map[option][]string{optValue: {"additional-suffix", "bytes", "filter", "line-bytes", "lines", "number", "separator", "suffix-length"}}),
	}
	csplitOptions = options{
		short: table(map[option][]byte{optValue: []byte("bn"), optTarget: []byte("f")}),
		long:  table(map[option][]string{optTarget: {"prefix"}, optValue: {"digits", "suffix-format"}}),
	}
	yqOptions = options{
		short: table(map[option][]byte{optValue: []byte("Iops"), optMakes: []byte("i")}),
		long: table(map[option][]string{
			optMakes:       {"in-place", "inplace"},
			optPattern:     {"expression"},
			optPatternFile: {"from-file"},
			optValue:       {"front-matter", "indent", "input-format", "output-format", "split-exp"},
		}),
	}
	uniqOptions = options{
		short: table(map[option][]byte{optValue: []byte("fsw")}),
		long:  table(map[option][]string{optValue: {"check-chars", "skip-chars", "skip-fields"}}),
	}
	xxdOptions = options{
		short: table(map[option][]byte{optValue: []byte("Rcglnos")}),
		long:  table(map[option][]string{optValue: {"cols", "groupsize", "len", "name", "offset", "seek"}}),

		dashedNames: []string{"EBCDIC", "autoskip", "bits", "capitalize", "cols", "groupsize", "include", "len", "name", "offset", "plain", "postscript", "ps", "revert", "seek", "uppercase"},
	}
	sqlReads       = regexp.MustCompile(`(?i)^\s*(?:(?:explain|select)\b[^;]*;?|\.(?:databases|dump|indexes|schema|tables)\b[^;\n]*)\s*$`)
	sqlWrites      = regexp.MustCompile(`(?i)\b(?:edit|load_extension|writefile)\b`)
	remoteCopiers  = []string{"rsync", "scp"}
	tarPrograms    = []string{"bsdtar", "tar"}
	mirrorPrograms = []string{cpioProgram, dittoProgram, paxProgram}
	copiers        = []string{"cp", "install", "link", "ln", "mv", "rsync", "scp"}
	screenNames    = []string{"-", "%"}
	inPlaceValues  = map[string]string{"perl": "CDEFIMVemx", "ruby": "CEFIKTWerx", "sed": "ef"}
	writerReadings = map[string][]options{
		"base64":   {base64Options},
		"bsdtar":   {bsdTarOptions},
		"cc":       {compilerOptions},
		"cp":       {copyOptions, moveOptions},
		"cpio":     {cpioOptions},
		"csplit":   {csplitOptions},
		"curl":     {curlOptions},
		"ditto":    {dittoOptions},
		"go":       {goOptions},
		"gpg":      {gpgOptions},
		"gpg2":     {gpgOptions},
		"install":  {installOptions, installSuffixOptions},
		"link":     {{}},
		"ln":       {moveOptions},
		"mv":       {moveOptions},
		"openssl":  {opensslOptions},
		"patch":    {patchOptions},
		"pax":      {paxOptions},
		"plutil":   {plutilOptions},
		"rsync":    {rsyncOptions},
		"scp":      {scpOptions},
		"script":   {typescriptOptions},
		"shred":    {shredOptions},
		"shuf":     {shufOptions},
		"sort":     {sortOptions},
		"split":    {splitOptions},
		"sqlite3":  {sqliteOptions},
		"strace":   {straceOptions},
		"tar":      {tarOptions, bsdTarOptions},
		"tee":      {{}},
		"time":     {timeOptions},
		"touch":    {touchOptions},
		"truncate": {truncateOptions},
		"uniq":     {uniqOptions},
		"unzip":    {unzipOptions},
		"wget":     {wgetOptions},
		"xxd":      {xxdOptions},
		"yq":       {yqOptions},
		zipProgram: {zipOptions},
	}
)

const shortestDotCommand = 3

var (
	compilers          = []string{"c++", "cc", "clang", "clang++", "g++", "gcc"}
	offeredAlone       = []string{"cc", "csplit", "go", "split", "yq"}
	goBuilds           = []string{"build", "test"}
	yqVerbs            = []string{"e", "ea", "eval", "eval-all"}
	targetWriters      = []string{"base64", "openssl", "shuf", "sort", "strace", "time"}
	gpgPrograms        = []string{"gpg", "gpg2"}
	sqliteFileCommands = []string{"backup", "clone", "excel", "log", "once", "output", "save"}
)

func writerNamed(name string) string {
	if slices.Contains(compilers, strings.TrimRight(name, versionMarks)) {
		return "cc"
	}
	return name
}

func writesFiles(name string) bool {
	name = writerNamed(name)
	_, edits := inPlaceValues[name]
	_, archives := switchArchivers[name]
	return edits || archives || writerReadings[name] != nil
}

func (o options) joinedArguments(args []string) arguments {
	return o.arguments(o.separated(args))
}

func (a arguments) destination() (string, []string) {
	if a.has(optTarget) {
		return a.last(optTarget), a.operands
	}
	if len(a.operands) < 2 {
		return "", nil
	}
	last := len(a.operands) - 1
	return a.operands[last], a.operands[:last]
}

func (s Spot) deletedBy(name string, args []string, call Call) deletion {
	switch name {
	case "mv":
		_, sources := moveOptions.joinedArguments(args).destination()
		return deletion{files: sources, any: true}
	case "rsync":
		given := rsyncOptions.joinedArguments(args)
		return deletion{files: s.synced(args, call).deletes(), any: given.has(optSources) || given.has(optExtras)}
	}
	if c, packs := compressors[name]; packs {
		return c.deletes(args)
	}
	if given, removes := archivedAway(name, args); removes {
		return deletion{files: packedFiles(name, given), any: true, listed: given.has(optNamed) || given.has(optNamesFile)}
	}
	return deletion{}
}

type deletion struct {
	files  []string
	any    bool
	listed bool
}

func archivedAway(name string, args []string) (given arguments, removes bool) {
	if archiver, known := switchArchivers[name]; known {
		given = archiver.arguments(args)
		return given, given.has(optSources)
	}
	switch {
	case name == zipProgram:
		given = zipOptions.joinedArguments(zipSpelledOut(args))
		return given, given.has(optSources)
	case slices.Contains(tarPrograms, name):
		given = tarOptions.joinedArguments(tarOptions.withDashes(args))
		return given, given.has(optSources) && given.has(optPacks)
	}
	return arguments{}, false
}

func packedFiles(name string, given arguments) []string {
	if slices.Contains(tarPrograms, name) {
		return given.packed()
	}
	return given.operands[min(1, len(given.operands)):]
}

func (a arguments) packed() []string {
	var files []string
	for _, member := range a.packedMembers() {
		files = append(files, packedFrom(member.folder, member.name))
	}
	return files
}

func (a arguments) packedMembers() []packedMember {
	var members []packedMember
	folder, taken := "", 0
	take := func(operands []string) {
		for _, file := range operands {
			members = append(members, packedMember{folder: folder, name: file})
		}
	}
	for _, option := range a.options {
		take(a.operands[taken:option.after])
		taken = option.after
		switch option.kind {
		case optFolder:
			folder = packedFrom(folder, option.value)
		case optAdds:
			take([]string{option.value})
		}
	}
	take(a.operands[taken:])
	return members
}

func packedFrom(folder, name string) string {
	if climbs(name) {
		return name
	}
	return entered(folder, name)
}

func syncPreviews(args []string) bool {
	return rsyncOptions.joinedArguments(args).has(optCheck)
}

func onOtherMachine(place string) bool {
	named := place
	if Unread(place) {
		named = inputQuotes.Replace(variable.ReplaceAllStringFunc(Written(place), hostInVariable))
	}
	host, _, _ := strings.Cut(named, "/")
	name, _, remote := strings.Cut(host, ":")
	return remote && !strings.ContainsAny(name, "`(){}")
}

func hostInVariable(read string) string {
	if strings.ContainsAny(read, ":/") {
		return read
	}
	return "host"
}

type writtenPath struct {
	folder string
	name   string
	unseen bool
}

func (w writtenPath) joined() string {
	switch {
	case w.folder == "":
		return w.name
	case Unread(w.folder), Unread(w.name):
		return UnreadWord(Written(w.folder) + "/" + Written(w.name))
	}
	if filepath.Clean(w.folder) == currentFolder {
		return "./" + w.name
	}
	return filepath.Join(w.folder, w.name)
}

func (s Spot) withMatches(name string, args []string, call Call) (matched []string, ok bool) {
	if !slices.Contains(copiers, name) {
		return nil, false
	}
	into, _ := writerReadings[name][0].joinedArguments(args).destination()
	for _, arg := range args {
		_, pattern := call.Patterns[arg]
		if pattern && (arg == into || namedExactly(filepath.Base(arg), "..") != never && slices.ContainsFunc(args, copiesFolders)) {
			return nil, false
		}
		if !pattern || Unread(arg) || call.AfterCd && !filepath.IsAbs(arg) {
			matched = append(matched, arg)
			continue
		}
		found, whole := s.matches(s.absolute(arg), call.Globs)
		if !whole || len(found) < 2 || !s.Effort.Spend(len(found)) {
			return nil, false
		}
		matched, ok = append(matched, found[1:]...), true
	}
	return matched, ok
}

func pathsBelow(folder string, names []string) []writtenPath {
	out := make([]writtenPath, len(names))
	for i, name := range names {
		out[i] = writtenPath{folder: folder, name: name}
	}
	return out
}

func writeTargets(name string, args []string) iter.Seq[string] {
	paths := writtenPaths(name, args)
	return func(yield func(string) bool) {
		for _, path := range paths {
			if !yield(path.joined()) {
				return
			}
		}
	}
}

func changedTargets(name string, args []string) iter.Seq[string] {
	if files, rewrites := rewritten(name, args); rewrites {
		return slices.Values(files)
	}
	return writeTargets(name, args)
}

func writtenPaths(name string, args []string) []writtenPath {
	name = writerNamed(name)
	if _, edits := inPlaceValues[name]; edits {
		if inPlace(name, args) {
			return pathsBelow("", operands(args))
		}
		return nil
	}
	if name == "dd" {
		return pathsBelow("", ddTargets(args))
	}
	if archiver, known := switchArchivers[name]; known {
		given := archiver.arguments(args)
		archive := min(1, len(given.operands))
		switch {
		case given.has(optPacks):
			return archivesNamed(given.operands[:archive], archiver.ending)
		case given.has(optMakes):
			return unpackedTo(given, given.operands[archive:])
		}
		return nil
	}
	if name == zipProgram {
		args = zipSpelledOut(args)
	}
	readings := writerReadings[name]
	if name == "unzip" && slices.ContainsFunc(args, takesBackLetter) {
		readings = []options{unzipWrites}
	}
	var paths []writtenPath
	for _, reading := range readings {
		words := args
		if slices.Contains(tarPrograms, name) {
			words = reading.withDashes(args)
		}
		paths = append(paths, writtenBy(name, reading.joinedArguments(words))...)
	}
	return paths
}

func takesBackLetter(arg string) bool {
	letters, option := strings.CutPrefix(opening(arg), "-")
	return option && letters != "-" && strings.Contains(letters, "-")
}

func mirrored(name string, given arguments) (into string, sources []string, mirrors bool) {
	switch {
	case name == cpioProgram && given.has(optPasses):
		return wordAt(given.operands, 0), nil, true
	case name == paxProgram && given.has(optMakes) && given.has(optPacks):
		last := max(len(given.operands)-1, 0)
		return wordAt(given.operands, last), given.operands[:last], true
	case name == dittoProgram && !given.has(optMakes) && !given.has(optPacks):
		into, sources = given.destination()
		return into, sources, true
	}
	return "", nil, false
}

func mirroredTo(name, into string, sources []string) []writtenPath {
	if into == "" {
		return nil
	}
	paths := []writtenPath{{name: into}}
	if Unread(into) {
		return paths
	}
	if len(sources) == 0 {
		return append(paths, writtenPath{folder: into, name: hiddenNames})
	}
	for _, source := range sources {
		if name == dittoProgram && !Unread(source) {
			source = filepath.Base(source)
		}
		if !Unread(source) {
			paths = append(paths, writtenPath{folder: into, name: source})
		}
	}
	return paths
}

func archivedBy(name string, given arguments) []writtenPath {
	into, sources, mirrors := mirrored(name, given)
	switch {
	case mirrors:
		return append(mirroredTo(name, into, sources), pathsBelow("", given.values(optRecords))...)
	case name == dittoProgram:
		into, _ = given.destination()
		paths := append(pathsBelow("", given.values(optRecords)), writtenPath{name: into, unseen: given.has(optMakes)})
		return slices.DeleteFunc(paths, toScreen)
	case given.has(optPacks):
		return slices.DeleteFunc(pathsBelow("", given.values(optTarget)), toScreen)
	case given.has(optMakes):
		return unpackedTo(given, given.operands)
	}
	return nil
}

func propertyListsBy(given arguments) []writtenPath {
	files := given.values(optTarget)
	if len(files) == 0 && given.has(optRewrites) && !slices.Contains(given.operands, plutilScreenFormat) {
		files = given.operands
	}
	return slices.DeleteFunc(pathsBelow("", files), toScreen)
}

func writtenBy(name string, given arguments) []writtenPath {
	switch {
	case slices.Contains(mirrorPrograms, name):
		return archivedBy(name, given)
	case name == "plutil":
		return propertyListsBy(given)
	case name == "cc":
		return compiledTo(given)
	case slices.Contains(targetWriters, name):
		return pathsBelow("", given.values(optTarget))
	case slices.Contains(gpgPrograms, name):
		return slices.DeleteFunc(pathsBelow("", append(given.values(optTarget), given.values(optRecords)...)), toScreen)
	case name == zipProgram:
		return zippedTo(given)
	case name == "script":
		return pathsBelow("", append(given.values(optTarget), given.operands[:min(1, len(given.operands))]...))
	case name == "sqlite3":
		return databaseWrites(given)
	case name == "go":
		return builtByGo(given)
	case name == "split":
		return []writtenPath{{name: cmp.Or(wordAt(given.operands, 1), currentFolder)}}
	case name == "csplit":
		return []writtenPath{{name: cmp.Or(given.last(optTarget), currentFolder)}}
	case name == "yq":
		return editedByYq(given)
	case name == "uniq", name == "xxd":
		return pathsBelow("", given.operands[min(1, len(given.operands)):min(2, len(given.operands))])
	case slices.Contains(tarPrograms, name) && given.has(optPacks):
		return slices.DeleteFunc(pathsBelow("", given.values(optTarget)), toScreen)
	case slices.Contains(tarPrograms, name) && !given.has(optMakes):
		return nil
	case slices.Contains(tarPrograms, name):
		return unpackedTo(given, given.operands)
	case name == "unzip":
		return unpackedTo(given, given.operands[min(1, len(given.operands)):])
	case slices.Contains(downloaders, name):
		return downloadedTo(name, given)
	case name == "patch":
		return patchedBy(given)
	case name == "shred", name == "tee", name == "touch", name == "truncate", given.has(optMakes):
		return pathsBelow("", given.operands)
	}
	if name == "ln" && len(given.operands) == 1 && !given.has(optTarget) && !Unread(given.operands[0]) {
		return []writtenPath{{name: filepath.Base(given.operands[0])}}
	}
	folder, sources := given.destination()
	remote := slices.Contains(remoteCopiers, name)
	if folder == "" || remote && onOtherMachine(folder) {
		return nil
	}
	paths := []writtenPath{{name: folder, unseen: remote && (given.has(optNamesFile) || slices.ContainsFunc(sources, bringsUnseen))}}
	if Unread(folder) {
		return paths
	}
	for _, source := range sources {
		if remote && onOtherMachine(source) {
			source = placeThere(source)
		}
		if Unread(source) {
			continue
		}
		name := filepath.Base(source)
		if given.keepsPaths() {
			_, after, marked := strings.Cut(source, "/./")
			name = source
			if marked && remote {
				name = after
			}
		}
		paths = append(paths, writtenPath{folder: folder, name: name})
	}
	return paths
}

func bringsUnseen(source string) bool {
	if !onOtherMachine(source) {
		return false
	}
	place := placeThere(source)
	return unclear(place) || strings.Contains(place, "{") || namesContents(place)
}

func (a arguments) keepsPaths() bool {
	return a.has(optWholePaths) || a.has(optNamesFile)
}

func placeThere(source string) string {
	if Unread(source) {
		place := placeThere(inputQuotes.Replace(Written(source)))
		if strings.ContainsAny(place, expansionChars) {
			return UnreadWord(place)
		}
		return place
	}
	if host, after, bracketed := strings.Cut(source, "]:"); bracketed && !strings.Contains(host, "/") {
		source = ":" + after
	}
	scheme, address, isAddress := strings.Cut(source, "://")
	_, place, _ := strings.Cut(source, ":")
	module, isModule := strings.CutPrefix(place, ":")
	if isAddress {
		_, place, _ = strings.Cut(address, "/")
		module, isModule = place, scheme == "rsync"
	}
	switch {
	case isModule && !strings.Contains(module, "/"), place == "":
		return currentFolder
	case isModule:
		return module
	}
	return place
}

func compiledTo(given arguments) []writtenPath {
	files := given.values(optTarget)
	if len(files) == 0 && len(given.operands) > 0 && !given.has(optCheck) {
		files = []string{currentFolder}
	}
	return pathsBelow("", append(files, given.values(optRecords)...))
}

func builtByGo(given arguments) []writtenPath {
	if !slices.Contains(goBuilds, wordAt(given.operands, 0)) {
		return nil
	}
	var paths []writtenPath
	files := slices.Concat(given.values(optTarget), given.values(optRecords), given.values(optProfiles))
	if !given.has(optTarget) && (given.operands[0] == "build" || given.has(optMakes) || given.has(optProfiles)) {
		files = append(files, currentFolder)
	}
	for _, file := range files {
		paths = append(paths, writtenPath{name: entered(given.last(optFolder), file)})
	}
	return paths
}

func editedByYq(given arguments) []writtenPath {
	files := given.operands
	if slices.Contains(yqVerbs, wordAt(files, 0)) {
		files = files[1:]
	}
	if len(files) > 1 && !given.has(optPattern) && !given.has(optPatternFile) {
		files = files[1:]
	}
	if !given.has(optMakes) {
		return nil
	}
	return pathsBelow("", files)
}

func databaseWrites(given arguments) []writtenPath {
	statements := append(given.values(optCode), given.operands[min(1, len(given.operands)):]...)
	var files []string
	for _, statement := range statements {
		files = append(files, dotCommandFiles(statement)...)
	}
	if len(given.operands) > 0 && !given.has(optCheck) && (len(statements) == 0 || slices.ContainsFunc(statements, changesDatabase)) {
		files = append(files, databaseFile(given.operands[0]))
	}
	return pathsBelow("", files)
}

func dotCommandFiles(statement string) []string {
	var files []string
	for line := range strings.Lines(inputQuotes.Replace(Written(statement))) {
		words := strings.Fields(line)
		if len(words) < 2 || !writesByDotCommand(words[0]) || strings.HasPrefix(words[1], "|") {
			continue
		}
		file := words[len(words)-1]
		if Unread(statement) {
			file = UnreadWord(file)
		}
		files = append(files, file)
	}
	return files
}

func writesByDotCommand(word string) bool {
	name, dotted := strings.CutPrefix(word, ".")
	return dotted && len(name) >= shortestDotCommand && slices.ContainsFunc(sqliteFileCommands, func(command string) bool { return strings.HasPrefix(command, name) })
}

func databaseFile(word string) string {
	address, isAddress := strings.CutPrefix(inputQuotes.Replace(Written(word)), "file:")
	if !isAddress {
		return word
	}
	file, _, _ := strings.Cut(address, "?")
	if afterHost, hasHost := strings.CutPrefix(file, "//"); hasHost {
		file = strings.TrimPrefix(afterHost, "localhost")
	}
	if Unread(word) {
		return UnreadWord(file)
	}
	return file
}

func changesDatabase(statement string) bool {
	return Unread(statement) || !sqlReads.MatchString(statement) || sqlWrites.MatchString(statement)
}

func patchedBy(given arguments) []writtenPath {
	if given.has(optCheck) {
		return nil
	}
	folder, files := given.last(optFolder), given.values(optTarget)
	if len(files) == 0 {
		files = given.operands[:min(1, len(given.operands))]
	}
	if len(files) == 0 {
		return []writtenPath{{name: cmp.Or(folder, currentFolder), unseen: true}}
	}
	paths := slices.DeleteFunc(pathsBelow("", append(files, given.values(optRecords)...)), toScreen)
	for i, path := range paths {
		paths[i].name = entered(folder, path.name)
	}
	return paths
}

func downloadedTo(name string, given arguments) []writtenPath {
	folder, files := given.last(optFolder), given.values(optTarget)
	named := name == "wget" && len(files) == 0
	if named || name == "curl" && given.has(optMakes) {
		for _, address := range given.operands {
			files = append(files, downloadedName(address))
		}
	} else if name == "wget" {
		folder = ""
	}
	paths := pathsBelow("", given.values(optRecords))
	if folder != "" && (named || len(files) > 0) {
		paths = append(paths, writtenPath{name: folder})
	}
	paths = append(paths, pathsBelow(folder, files)...)
	return slices.DeleteFunc(paths, toScreen)
}

func toScreen(w writtenPath) bool {
	return slices.Contains(screenNames, w.name)
}

func downloadedName(address string) string {
	bare := inputQuotes.Replace(Written(address))
	if at := strings.IndexAny(bare, "?#"); at >= 0 {
		bare = bare[:at]
	}
	name := path.Base(bare)
	if strings.ContainsAny(name, expansionChars) {
		return UnreadWord(name)
	}
	return name
}

func unpackedTo(given arguments, members []string) []writtenPath {
	if given.has(optCheck) {
		return nil
	}
	folders := given.values(optFolder)
	if top := given.last(optTopFolder); top != "" {
		folders = append(folders, top)
	}
	folder := ""
	var paths []writtenPath
	for _, next := range folders {
		folder = entered(folder, next)
		paths = append(paths, writtenPath{name: folder, unseen: true})
	}
	if folder == "" {
		paths = append(paths, writtenPath{name: currentFolder, unseen: true})
	}
	return append(paths, pathsBelow(folder, members)...)
}

func unseenFolders(name string, args []string) []string {
	var folders []string
	if name == lrzUntar {
		given := compressors[name].given(args)
		if !checksOnly(given) {
			folders = append(folders, cmp.Or(given.last(optFolder), currentFolder))
		}
		return folders
	}
	for _, path := range writtenPaths(name, args) {
		if path.unseen {
			folders = append(folders, path.joined())
		}
	}
	return folders
}

func (s Spot) unseenHold(name string, call Call) Hold {
	for _, folder := range unseenFolders(name, call.Words[1:]) {
		if Unread(folder) {
			path, ok := InHome(folder, s.Places.Home)
			if !ok {
				continue
			}
			folder = path
		}
		w := Write{Path: folder, Place: call.Place, Globs: call.Globs}
		if !s.Effort.Spend(w.steps(folder)) {
			return s.ExhaustedHold()
		}
		candidates := s.writtenAt(w, folder)
		if at := slices.IndexFunc(candidates, s.ownPlaces().touchOwn); at >= 0 {
			return s.hold(HoldMayWriteOwn, Tilde(candidates[at], s.Places.Home))
		}
	}
	return Hold{}
}

func entered(folder, next string) string {
	opens := inputQuotes.Replace(Written(next))
	if folder == "" || strings.HasPrefix(opens, "/") || Unread(next) && strings.HasPrefix(opens, "$") {
		return next
	}
	return writtenPath{folder: folder, name: next}.joined()
}

func inPlace(name string, args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return shortFlag(a, 'i', inPlaceValues[name]) || name == "sed" && (shortFlag(a, 'I', inPlaceValues[name]) || shortened(a, "--in-place"))
	})
}
