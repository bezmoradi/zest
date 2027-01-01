package domain

type wrapper struct {
	options

	assigns  bool
	dash     bool
	account  bool
	operands int
	verb     string
	joins    bool
	trailing bool

	mayLackOperand bool
	startsShell    bool
	entersOperand  bool
}

var followsNone = []string{"gdb", "lldb", "parallel", "screen", "tmux"}

const defaultShell = "sh"

var personality = options{
	short: table(map[option][]byte{optFlag: []byte("3BFILRSTXZv")}),
	long: table(map[option][]string{optFlag: {
		"32bit", "3gb", "4gb", "addr-compat-layout", "addr-no-randomize", "fdpic-funcptrs", "mmap-page-zero", "read-implies-exec", "short-inode", "sticky-timeouts", "uname-2.6", "verbose", "whole-seconds",
	}}),
}

var commandWrappers = map[string]wrapper{
	"bundle":  {verb: "exec", long: table(map[option][]string{optValue: {"gemfile"}})},
	"busybox": {},
	"caffeinate": {
		short: table(map[option][]byte{optFlag: []byte("dimsu"), optValue: []byte("tw")}),
	},
	"chrt": {
		short:    table(map[option][]byte{optFlag: []byte("GRabdefimorv"), optLookup: []byte("p"), optValue: []byte("DPT")}),
		long:     table(map[option][]string{optFlag: {"all-tasks", "batch", "deadline", "ext", "fifo", "idle", "max", "other", "reclaim-grub", "reset-on-fork", "rr", "verbose"}, optLookup: {"pid"}, optValue: {"sched-deadline", "sched-period", "sched-runtime"}}),
		operands: 1,
	},
	"chroot": {
		startsShell:   true,
		entersOperand: true,
		short:         table(map[option][]byte{optFlag: []byte("n"), optValue: []byte("Ggu")}),
		long:          table(map[option][]string{optFlag: {"skip-chdir"}, optValue: {"groups", "userspec"}}),
		operands:      1,
	},
	"direnv": {verb: "exec", operands: 1},
	"flock": {
		short: table(map[option][]byte{optFlag: []byte("Fenosux"), optValue: []byte("Ew"), optScript: []byte("c")}),
		long: table(map[option][]string{
			optFlag:   {"close", "exclusive", "no-fork", "nonblock", "shared", "unlock", "verbose"},
			optScript: {"command"},
			optValue:  {"conflict-exit-code", "timeout", "wait"},
		}),
		operands: 1,
		trailing: true,
	},
	"ionice": {
		short: table(map[option][]byte{optFlag: []byte("t"), optLookup: []byte("Ppu"), optValue: []byte("cn")}),
		long:  table(map[option][]string{optFlag: {"ignore"}, optLookup: {"pgid", "pid", "uid"}, optValue: {"class", "classdata"}}),
	},
	"aarch64": {options: personality, startsShell: true},
	"i386":    {options: personality, startsShell: true},
	"linux32": {options: personality, startsShell: true},
	"linux64": {options: personality, startsShell: true},
	"uname26": {options: personality, startsShell: true},
	"x86_64":  {options: personality, startsShell: true},
	"npx": {
		short: table(map[option][]byte{optFlag: []byte("y"), optScript: []byte("c"), optValue: []byte("pw")}),
		long:  table(map[option][]string{optFlag: {"ignore-existing", "include-workspace-root", "no", "no-install", "quiet", "workspaces", "yes"}, optScript: {"call"}, optValue: {"package", "workspace"}}),
	},
	"nsenter": {
		startsShell: true,
		short:       table(map[option][]byte{optAttached: []byte("CTUimnpu"), optFlag: []byte("FVZaceh"), optMayFolder: []byte("Wrw"), optValue: []byte("GStN")}),
		long:        table(map[option][]string{optFlag: {"all", "cgroup", "env", "follow-context", "ipc", "join-cgroup", "keep-caps", "mount", "net", "no-fork", "pid", "preserve-credentials", "time", "user", "user-parent", "uts"}, optMayFolder: {"root", "wd", "wdns"}, optValue: {"net-socket", "setgid", "setuid", "target"}}),
	},
	"pipenv": {verb: "run", short: table(map[option][]byte{optFlag: []byte("qv")}), long: table(map[option][]string{optFlag: {"quiet", "verbose"}, optValue: {"python"}})},
	"pnpm": {
		verb:  "exec",
		short: table(map[option][]byte{optFlag: []byte("rw"), optFolder: []byte("C"), optJoins: []byte("c"), optValue: []byte("F")}),
		long:  table(map[option][]string{optFlag: {"no-bail", "parallel", "recursive", "silent", "workspace-root"}, optFolder: {"dir"}, optJoins: {"shell-mode"}, optValue: {"filter", "resume-from"}}),
	},
	"sandbox-exec": {short: table(map[option][]byte{optValue: []byte("Dfnp")})},
	"script": {
		startsShell: true,
		short:       table(map[option][]byte{optFlag: []byte("Faefkpqr"), optValue: []byte("BEIOTmo"), optScript: []byte("c")}),
		long: table(map[option][]string{
			optFlag:   {"append", "flush", "force", "quiet", "return"},
			optScript: {"command"},
			optValue:  {"echo", "log-in", "log-io", "log-out", "log-timing", "logging-format", "output-limit"},
		}),
		operands: 1,
		trailing: true,
	},
	"setarch": {options: personality, operands: 1, trailing: true, mayLackOperand: true, startsShell: true},
	"setsid": {
		short: table(map[option][]byte{optFlag: []byte("cfw")}),
		long:  table(map[option][]string{optFlag: {"ctty", "fork", "wait"}}),
	},
	"sshpass": {short: table(map[option][]byte{optFlag: []byte("ev"), optValue: []byte("Pdfp")})},
	"stdbuf": {
		short: table(map[option][]byte{optValue: []byte("eio")}),
		long:  table(map[option][]string{optValue: {"error", "input", "output"}}),
	},
	"strace": {
		short: table(map[option][]byte{optFlag: []byte("CDFTVZcdfhiknqrtvwxyz"), optValue: []byte("EIOPSUXabeopsu")}),
	},
	"taskset": {
		short:    table(map[option][]byte{optFlag: []byte("acp")}),
		long:     table(map[option][]string{optFlag: {"all-tasks", "cpu-list", "pid"}}),
		operands: 1,
	},
	"systemd-run": {
		startsShell: true,
		short:       table(map[option][]byte{optFlag: []byte("GPRSdqrtv"), optValue: []byte("EHMpu")}),
		long: table(map[option][]string{
			optFlag:   {"collect", "ignore-failure", "no-ask-password", "no-block", "no-pager", "pipe", "pty", "quiet", "remain-after-exit", "same-dir", "same-root-dir", "scope", "send-sighup", "shell", "slice-inherit", "system", "user", "verbose", "wait"},
			optFolder: {"root-directory", "working-directory"},
			optValue: {
				"background", "description", "expand-environment", "gid", "host", "machine", "nice", "on-active", "on-boot", "on-calendar", "on-startup", "on-unit-active", "on-unit-inactive",
				"path-property", "property", "service-type", "setenv", "slice", "socket-property", "timer-property", "uid", "unit",
			},
		}),
	},
	"toybox": {},
	"unshare": {
		startsShell: true,
		short:       table(map[option][]byte{optFlag: []byte("CTUcfimnpru"), optFolder: []byte("Rw"), optValue: []byte("GSl")}),
		long: table(map[option][]string{
			optFlag:   {"cgroup", "fork", "forward-signals", "ipc", "keep-caps", "kill-child", "map-auto", "map-current-user", "map-root-user", "mount", "mount-binfmt", "mount-proc", "net", "pid", "time", "user", "uts"},
			optFolder: {"root", "wd"},
			optValue:  {"boottime", "load-interp", "map-group", "map-groups", "map-user", "map-users", "monotonic", "propagation", "setgid", "setgroups", "setuid"},
		}),
	},
	"watch": {
		short: table(map[option][]byte{optFlag: []byte("Cbcdefgprtw"), optPasses: []byte("x"), optValue: []byte("nqs")}),
		long: table(map[option][]string{
			optFlag:   {"beep", "chgexit", "color", "differences", "errexit", "follow", "no-color", "no-rerun", "no-title", "no-wrap", "precise"},
			optPasses: {"exec"},
			optValue:  {"equexit", "interval", "shotsdir"},
		}),
		joins: true,
	},
	"xcrun": {
		long: table(map[option][]string{
			optFlag:   {"k", "kill-cache", "l", "log", "n", "no-cache", "r", "run", "v", "verbose"},
			optLookup: {"f", "find"},
			optValue:  {"sdk", "toolchain"},
		}),
		exact:  true,
		dashed: true,
	},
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
	"pkexec": {
		short:   table(map[option][]byte{optValue: []byte("u")}),
		long:    table(map[option][]string{optFlag: {"disable-internal-agent", "help", "keep-cwd", "version"}, optValue: {"user"}}),
		account: true,
	},
	"run0": {
		short: table(map[option][]byte{optFlag: []byte("Vh"), optFolder: []byte("D"), optValue: []byte("gu")}),
		long: table(map[option][]string{
			optFlag:   {"help", "no-ask-password", "pipe", "pty", "slice-inherit", "version", "via-shell"},
			optFolder: {"chdir"},
			optValue:  {"background", "description", "group", "machine", "nice", "property", "setenv", "shell-prompt-prefix", "slice", "unit", "user"},
		}),
		account: true,
	},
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
