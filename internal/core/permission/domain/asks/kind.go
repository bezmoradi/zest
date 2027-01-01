package asks

import (
	"slices"
	"strconv"
	"strings"
)

type Kind struct {
	name  string
	label string
	about string
}

const Every = "all"

var (
	DeleteOutside  = Kind{name: "delete-outside", label: "deleting outside the project", about: "It deletes or moves away something outside the project, or at a path Zest can't be sure of. This kind also keeps autopilot off in your home folder."}
	OtherUser      = Kind{name: "other-user", label: "running as another user", about: "It runs as another user, such as with sudo."}
	Publish        = Kind{name: "publish", label: "git push and publishing", about: "It sends code or a package to others, such as with git push or npm publish."}
	Cloud          = Kind{name: "cloud", label: "changes in the cloud", about: "It changes or deletes something in the cloud, in a cluster or on GitHub."}
	Disk           = Kind{name: "disk", label: "wiping a disk", about: "It can erase a whole disk."}
	ZestRules      = Kind{name: "zest-rules", label: "changing Zest's own rules", about: "It changes Zest's own settings, permissions, sign-ins, extensions or program."}
	Unreadable     = Kind{name: "unreadable", label: "commands Zest can't read", about: "Zest can't tell what the command will do."}
	Downloads      = Kind{name: "downloads", label: "running a download", about: "It runs something straight from the internet, or installs an add-on of a tool."}
	GitDiscard     = Kind{name: "git-discard", label: "throwing away git work", about: "It throws away uncommitted changes, a stash or a branch."}
	NoUndo         = Kind{name: "no-undo", label: "deletes `/undo` can't bring back", about: "It deletes something in the project that `/undo` doesn't keep, such as an ignored file or the .git folder."}
	GitHooks       = Kind{name: "git-hooks", label: "git hooks and git config", about: "It changes what git runs, such as a hook or a repository's config."}
	HomeSettings   = Kind{name: "home-settings", label: "settings in your home folder", about: "It changes a settings file there, such as ~/.zshrc."}
	ProtectedFiles = Kind{name: "protected-files", label: "secret and read-only files", about: "It reads or edits a file whose name looks secret, or edits a read-only one."}
	Repeats        = Kind{name: "repeats", label: "repeating an unfinished action", about: "It repeats something that was cut off, so it may happen twice."}
	ChangedTools   = Kind{name: "changed-tools", label: "command tools that changed", about: "It calls a command tool that changed since the session last used it."}

	kinds    = Set{DeleteOutside, OtherUser, Publish, Cloud, Disk, ZestRules, Unreadable, Downloads, GitDiscard, NoUndo, GitHooks, HomeSettings, ProtectedFiles, Repeats, ChangedTools}
	defaults = Set{DeleteOutside, OtherUser, Publish, Cloud, Disk, ZestRules}
)

type Set []Kind

func All() Set {
	return slices.Clone(kinds)
}

func Defaults() Set {
	return slices.Clone(defaults)
}

func Named(name string) (Kind, bool) {
	at := slices.IndexFunc(kinds, func(k Kind) bool { return k.name == name })
	if at < 0 {
		return Kind{}, false
	}
	return kinds[at], true
}

func Unknown(name string) string {
	return strconv.Quote(name) + " isn't a kind of question; the kinds are " + strings.Join(kinds.Names(), ", ")
}

func (k Kind) Name() string {
	return k.name
}

func (k Kind) Label() string {
	return k.label
}

func (k Kind) About() string {
	return k.about
}

func (s Set) Has(kind Kind) bool {
	return slices.Contains(s, kind)
}

func (s Set) With(kind Kind) Set {
	return s.only(func(k Kind) bool { return k == kind || s.Has(k) })
}

func (s Set) Without(kind Kind) Set {
	return s.only(func(k Kind) bool { return k != kind && s.Has(k) })
}

func (s Set) only(kept func(Kind) bool) Set {
	return slices.DeleteFunc(All(), func(k Kind) bool { return !kept(k) })
}

func (s Set) Names() []string {
	out := make([]string, len(s))
	for i, k := range s {
		out[i] = k.name
	}
	return out
}
