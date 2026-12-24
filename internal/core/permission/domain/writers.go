package domain

import (
	"io/fs"
	"iter"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	rsyncValues   = "BMTe@"
	currentFolder = "."
)

var (
	copyLong = map[option][]string{
		optFlag: {
			"archive", "attributes-only", "backup", "context", "copy-contents", "debug", "dereference", "directory", "exchange", "force", "interactive", "keep-directory-symlink", "link", "logical",
			"no-clobber", "no-copy", "no-dereference", "no-target-directory", "one-file-system", "parents", "physical", "preserve", "recursive", "reflink", "relative", "remove-destination",
			"strip-trailing-slashes", "symbolic", "symbolic-link", "update", "verbose",
		},
		optValue:  {"no-preserve", "sparse", "suffix"},
		optTarget: {"target-directory"},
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
		short: table(map[option][]byte{optValue: []byte("gmo"), optTarget: []byte("t"), optMakes: []byte("d")}),
		long:  table(installLong),
	}
	installSuffixOptions = options{
		short: table(map[option][]byte{optValue: []byte("Sgmo"), optTarget: []byte("t"), optMakes: []byte("d")}),
		long:  table(installLong),
	}
	truncateOptions = options{
		short: table(map[option][]byte{optValue: []byte("rs")}),
		long:  table(map[option][]string{optFlag: {"io-blocks", "no-create"}, optValue: {"reference", "size"}}),
	}
	rsyncOptions = options{
		exact: true,
		short: table(map[option][]byte{optValue: []byte("BMTef@"), optCheck: []byte("n")}),
		long: table(map[option][]string{
			optCheck: {"dry-run"},
			optValue: {
				"address", "backup-dir", "block-size", "bwlimit", "checksum-choice", "checksum-seed", "chmod", "chown", "compare-dest", "compress-choice", "compress-level", "contimeout", "copy-as",
				"copy-dest", "debug", "early-input", "exclude", "exclude-from", "files-from", "filter", "groupmap", "iconv", "include", "include-from", "info", "link-dest", "log-file",
				"log-file-format", "max-alloc", "max-delete", "max-size", "min-size", "modify-window", "only-write-batch", "out-format", "outbuf", "partial-dir", "password-file", "port",
				"protocol", "read-batch", "remote-option", "rsh", "rsync-path", "skip-compress", "sockopts", "stop-after", "stop-at", "suffix", "temp-dir", "timeout", "usermap", "write-batch",
			},
			optSources: {"remove-sent-files", "remove-source-files"},
			optExtras:  {"del", "delete", "delete-after", "delete-before", "delete-delay", "delete-during", "delete-excluded", "delete-missing-args"},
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
	tarOptions = options{
		short: table(map[option][]byte{optValue: []byte("bgHIKLNTVX"), optFolder: []byte("C"), optMakes: []byte("x"), optPacks: []byte("cru"), optTarget: []byte("f"), optCheck: []byte("O")}),
		long: table(map[option][]string{
			optCheck:     {"to-stdout"},
			optMakes:     {"extract", "get"},
			optFolder:    {"cd", "directory"},
			optPacks:     {"append", "create", "update"},
			optSources:   {"remove-files"},
			optTarget:    {"file"},
			optTopFolder: {"one-top-level"},
			optValue: {
				"blocking-factor", "exclude", "exclude-from", "files-from", "format", "group", "listed-incremental", "mode", "newer", "newer-mtime", "owner", "starting-file", "strip-components",
				"suffix", "transform", "use-compress-program", "xform",
			},
		}),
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
	tarPrograms    = []string{"bsdtar", "tar"}
	copiers        = []string{"cp", "install", "ln", "mv", "rsync"}
	screenNames    = []string{"-", "%"}
	inPlaceValues  = map[string]string{"perl": "CDEFIMVemx", "ruby": "CEFIKTWerx", "sed": "ef"}
	writerReadings = map[string][]options{
		"bsdtar":   {tarOptions},
		"cp":       {copyOptions, moveOptions},
		"curl":     {curlOptions},
		"install":  {installOptions, installSuffixOptions},
		"ln":       {moveOptions},
		"mv":       {moveOptions},
		"rsync":    {rsyncOptions},
		"sort":     {sortOptions},
		"tar":      {tarOptions},
		"tee":      {{}},
		"touch":    {touchOptions},
		"truncate": {truncateOptions},
		"unzip":    {unzipOptions},
		"wget":     {wgetOptions},
	}
)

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

func deletedBy(name string, args []string) ([]string, bool) {
	if name != "mv" && name != "rsync" {
		return nil, false
	}
	if name == "mv" {
		_, sources := moveOptions.joinedArguments(args).destination()
		return sources, true
	}
	out, emptied := synced(args)
	if emptied != "" {
		out = append(slices.Clone(out), emptied)
	}
	given := rsyncOptions.joinedArguments(args)
	return out, given.has(optSources) || given.has(optExtras)
}

func synced(args []string) (taken []string, emptied string) {
	given := rsyncOptions.joinedArguments(args)
	folder, sources := given.destination()
	if given.has(optSources) {
		taken = sources
	}
	if given.has(optExtras) && folder != "" && !onOtherMachine(folder) {
		emptied = folder
		if !Unread(folder) && !entersFolder(folder) {
			emptied += "/"
		}
	}
	return taken, emptied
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

func excludedFromSync(args []string) []string {
	var out []string
	for i, arg := range args {
		option, value, attached := strings.Cut(arg, "=")
		switch {
		case option == "--delete-excluded", strings.HasPrefix(option, "--include"), option == "--filter", shortFlag(arg, 'f', rsyncValues), shortFlag(arg, 'F', rsyncValues):
			return nil
		case option == "--exclude" && !attached:
			out = append(out, wordAt(args, i+1))
		case option == "--exclude":
			out = append(out, value)
		}
	}
	return out
}

func excludes(patterns []string, rel string, entry fs.DirEntry) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		pattern, onlyFolders := strings.CutSuffix(pattern, "/")
		switch {
		case onlyFolders && !entry.IsDir():
			return false
		case strings.Contains(pattern, "/"):
			return strings.TrimPrefix(pattern, "/") == rel
		}
		return namedExactly(pattern, entry.Name()) == surely
	})
}

type writtenPath struct {
	folder string
	name   string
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
	if _, edits := inPlaceValues[name]; edits {
		if inPlace(name, args) {
			return pathsBelow("", operands(args))
		}
		return nil
	}
	if name == "dd" {
		return pathsBelow("", ddTargets(args))
	}
	if slices.Contains(tarPrograms, name) {
		args = tarOptions.withDashes(args)
	}
	var paths []writtenPath
	for _, reading := range writerReadings[name] {
		paths = append(paths, writtenBy(name, reading.joinedArguments(args))...)
	}
	return paths
}

func writtenBy(name string, given arguments) []writtenPath {
	switch {
	case name == "sort":
		return pathsBelow("", given.values(optTarget))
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
	case name == "tee", name == "touch", name == "truncate", given.has(optMakes):
		return pathsBelow("", given.operands)
	}
	if name == "ln" && len(given.operands) == 1 && !given.has(optTarget) && !Unread(given.operands[0]) {
		return []writtenPath{{name: filepath.Base(given.operands[0])}}
	}
	folder, sources := given.destination()
	if folder == "" {
		return nil
	}
	paths := []writtenPath{{name: folder}}
	if Unread(folder) {
		return paths
	}
	for _, source := range sources {
		if !Unread(source) {
			paths = append(paths, writtenPath{folder: folder, name: filepath.Base(source)})
		}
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
		paths = append(paths, writtenPath{name: folder})
	}
	if folder == "" {
		paths = append(paths, writtenPath{name: currentFolder})
	}
	return append(paths, pathsBelow(folder, members)...)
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
