package domain

var (
	fdPrograms = []string{"fd", "fdfind"}

	fdOptions = options{
		exact: true,
		short: table(map[option][]byte{optFlag: []byte("01FHILVaghilpqsu"), optValue: []byte("EScdejot"), optRuns: []byte("Xx")}),
		long: table(map[option][]string{
			optFlag: {
				"absolute-path", "case-sensitive", "fixed-strings", "follow", "full-path", "glob", "has-results", "help", "hidden", "hyperlink", "ignore", "ignore-case", "ignore-vcs", "list-details",
				"no-follow", "no-hidden", "no-ignore", "no-ignore-parent", "no-ignore-vcs", "no-require-git", "one-file-system", "print0", "prune", "quiet", "regex",
				"relative-path", "require-git", "show-errors", "strip-cwd-prefix", "unrestricted", "version",
			},
			optValue: {
				"and", "base-directory", "batch-size", "change-newer-than", "change-older-than", "changed-after", "changed-before", "changed-within", "color", "exact-depth", "exclude", "extension",
				"format", "ignore-file", "max-depth", "max-results", "min-depth", "newer", "older", "owner", "path-separator", "search-path", "size", "threads", "type",
			},
			optRuns: {"exec", "exec-batch"},
		}),
	}
)
