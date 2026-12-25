package domain

type wrapper struct {
	options

	assigns  bool
	dash     bool
	account  bool
	operands int
	verb     string
}

var commandWrappers = map[string]wrapper{
	"sudo": {
		short: table(map[option][]byte{optFlag: []byte("AbBEeHiKklnNPSsVv"), optValue: []byte("CRTUcgprtu"), optFolder: []byte("D")}),
		long: table(map[option][]string{
			optFlag:   {"askpass", "background", "bell", "edit", "help", "list", "login", "non-interactive", "preserve-env", "preserve-groups", "remove-timestamp", "reset-timestamp", "set-home", "shell", "stdin", "validate", "version"},
			optFolder: {"chdir"},
			optValue:  {"chroot", "close-from", "command-timeout", "group", "host", "login-class", "other-user", "prompt", "role", "type", "user"},
		}),
		assigns: true,
		account: true,
	},
	"doas": {short: table(map[option][]byte{optFlag: []byte("Lns"), optValue: []byte("Cu")}), account: true},
	"env": {
		short: table(map[option][]byte{optFlag: []byte("0v"), optClear: []byte("i"), optValue: []byte("P"), optUnset: []byte("u"), optFolder: []byte("C"), optSplit: []byte("S")}),
		long: table(map[option][]string{
			optFlag:   {"block-signal", "debug", "default-signal", "ignore-signal", "list-signal-handling", "null"},
			optClear:  {"ignore-environment"},
			optUnset:  {"unset"},
			optFolder: {"chdir"},
			optSplit:  {"split-string"},
		}),
		assigns: true,
		dash:    true,
	},
	"arch": {
		long: table(map[option][]string{
			optFlag:   {"32", "64", "arm64", "arm64e", "c", "h", "i386", "x86_64", "x86_64h"},
			optAssign: {"e"},
			optValue:  {"arch", "d"},
		}),
		exact:  true,
		dashed: true,
	},
	"-":         {},
	"noglob":    {},
	"nocorrect": {},
	"repeat":    {operands: 1},
	"builtin":   {},
	"command":   {short: table(map[option][]byte{optFlag: []byte("p"), optLookup: []byte("vV")})},
	"exec":      {short: table(map[option][]byte{optFlag: []byte("l"), optClear: []byte("c"), optValue: []byte("a")})},
	"nohup":     {},
	"nice": {
		short: table(map[option][]byte{optValue: []byte("n")}),
		long:  table(map[option][]string{optValue: {"adjustment"}}),
	},
	"time": {
		short: table(map[option][]byte{optFlag: []byte("ahlpqvV"), optValue: []byte("of")}),
		long:  table(map[option][]string{optFlag: {"append", "portability", "quiet", "verbose"}, optValue: {"format", "output"}}),
	},
	"timeout": {
		short:    table(map[option][]byte{optFlag: []byte("fpv"), optValue: []byte("ks")}),
		long:     table(map[option][]string{optFlag: {"foreground", "preserve-status", "verbose"}, optValue: {"kill-after", "signal"}}),
		operands: 1,
	},
	"uv": {
		verb:  "run",
		exact: true,
		short: table(map[option][]byte{optFlag: []byte("Uqsv"), optValue: []byte("Ccfipw")}),
		long: table(map[option][]string{
			optFlag:   {"active", "all-extras", "all-groups", "all-packages", "exact", "frozen", "gui-script", "isolated", "locked", "managed-python", "no-config", "no-dev", "no-env-file", "no-project", "no-sync", "offline", "only-dev", "quiet", "refresh", "reinstall", "script", "upgrade", "verbose"},
			optValue:  {"cache-dir", "color", "config-file", "default-index", "env-file", "extra", "find-links", "group", "index", "index-url", "no-extra", "no-group", "only-group", "package", "project", "python", "with", "with-editable", "with-requirements"},
			optFolder: {"directory"},
		}),
	},
	"poetry": {
		verb:  "run",
		exact: true,
		short: table(map[option][]byte{optFlag: []byte("nqv"), optValue: []byte("P"), optFolder: []byte("C")}),
		long: table(map[option][]string{
			optFlag:   {"ansi", "no-ansi", "no-cache", "no-interaction", "no-plugins", "quiet", "verbose"},
			optValue:  {"project"},
			optFolder: {"directory"},
		}),
	},
	"xargs": {
		short: table(map[option][]byte{optFlag: []byte("0oprtx"), optAttached: []byte("eil"), optEach: []byte("n"), optValue: []byte("ELPRSads"), optReplace: []byte("IJ")}),
		long: table(map[option][]string{
			optFlag:    {"eof", "exit", "interactive", "max-lines", "no-run-if-empty", "null", "open-tty", "show-limits", "verbose"},
			optReplace: {"replace"},
			optEach:    {"max-args"},
			optValue:   {"arg-file", "delimiter", "max-chars", "max-procs", "process-slot-var"},
		}),
	},
}
