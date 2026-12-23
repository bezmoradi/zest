package domain

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

const rsyncValues = "BMTe@"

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
		short: table(map[option][]byte{optValue: []byte("BMTef@")}),
		long: table(map[option][]string{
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
	inPlaceValues  = map[string]string{"perl": "CDEFIMVemx", "sed": "ef"}
	writerReadings = map[string][]options{
		"cp":       {copyOptions, moveOptions},
		"install":  {installOptions, installSuffixOptions},
		"ln":       {moveOptions},
		"mv":       {moveOptions},
		"rsync":    {rsyncOptions},
		"tee":      {{}},
		"truncate": {truncateOptions},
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
	if given.has(optExtras) && folder != "" {
		emptied = folder
		if !Unread(folder) && !entersFolder(folder) {
			emptied += "/"
		}
	}
	return taken, emptied
}

func syncPreviews(args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return arg == "--dry-run" || shortFlag(arg, 'n', rsyncValues) })
}

func onOtherMachine(place string) bool {
	host, _, _ := strings.Cut(opening(place), "/")
	return strings.Contains(host, ":")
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

func writeTargets(name string, args []string) []string {
	if name == "sed" || name == "perl" {
		if inPlace(name, args) {
			return operands(args)
		}
		return nil
	}
	var targets []string
	for _, reading := range writerReadings[name] {
		targets = append(targets, writtenBy(name, reading.joinedArguments(args))...)
	}
	return targets
}

func writtenBy(name string, given arguments) []string {
	if name == "tee" || name == "truncate" || given.has(optMakes) {
		return given.operands
	}
	if name == "ln" && len(given.operands) == 1 && !given.has(optTarget) && !Unread(given.operands[0]) {
		return []string{filepath.Base(given.operands[0])}
	}
	folder, sources := given.destination()
	if folder == "" {
		return nil
	}
	targets := []string{folder}
	if Unread(folder) {
		return targets
	}
	for _, source := range sources {
		if !Unread(source) {
			targets = append(targets, filepath.Join(folder, filepath.Base(source)))
		}
	}
	return targets
}

func inPlace(name string, args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return shortFlag(a, 'i', inPlaceValues[name]) || name == "sed" && (shortFlag(a, 'I', inPlaceValues[name]) || shortened(a, "--in-place"))
	})
}
