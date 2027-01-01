package configs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	runsConfigured = "runs programs the repository's own settings name, such as core.fsmonitor, core.pager and diff.external in .git/config, and its `--output` and `--ext-diff` options write files and run programs with plain words"
	runsCommands   = "runs any command given in its arguments"
	runsProject    = "runs the project's own code or scripts"
)

var projectCodeWords = map[string]string{
	"git":      runsConfigured,
	"find":     "runs commands through -exec, -execdir, -ok and -okdir",
	"rg":       "runs a program on each file through --pre",
	"xargs":    runsCommands,
	"env":      runsCommands,
	"command":  runsCommands,
	"exec":     runsCommands,
	"eval":     runsCommands,
	"nice":     runsCommands,
	"nohup":    runsCommands,
	"time":     runsCommands,
	"timeout":  runsCommands,
	"sudo":     runsCommands,
	"sh":       runsCommands,
	"bash":     runsCommands,
	"zsh":      runsCommands,
	"make":     runsProject,
	"gmake":    runsProject,
	"just":     runsProject,
	"task":     runsProject,
	"go":       runsProject,
	"cargo":    runsProject,
	"npm":      runsProject,
	"npx":      runsProject,
	"pnpm":     runsProject,
	"yarn":     runsProject,
	"bun":      runsProject,
	"deno":     runsProject,
	"node":     runsProject,
	"python":   runsProject,
	"python3":  runsProject,
	"pip":      runsProject,
	"pip3":     runsProject,
	"uv":       runsProject,
	"poetry":   runsProject,
	"pytest":   runsProject,
	"tox":      runsProject,
	"ruby":     runsProject,
	"bundle":   runsProject,
	"rake":     runsProject,
	"perl":     runsProject,
	"php":      runsProject,
	"composer": runsProject,
	"gradle":   runsProject,
	"gradlew":  runsProject,
	"mvn":      runsProject,
	"mvnw":     runsProject,
	"dotnet":   runsProject,
	"swift":    runsProject,
	"docker":   "runs containers and builds that the project's Dockerfile and compose files define",
}

func Lint(cfg Config, repositoryTop func(string) (string, bool, error), homeOf func(string) (string, bool)) []string {
	var warnings []string
	for i, entry := range cfg.User.Allow {
		if len(entry.Words) == 0 {
			continue
		}
		first := filepath.Base(entry.Words[0])
		if reason, ok := projectCodeWords[first]; ok {
			warnings = append(warnings, fmt.Sprintf("permissions.allow entry %d, %s: %s %s, so this entry can run code the project or the model controls without asking", i+1, entry.Typed(), first, reason))
		} else if entry.OpensFileChanger() {
			warnings = append(warnings, fmt.Sprintf("permissions.allow entry %d, %s: it lets every such command run without asking, whatever file it deletes, writes or sends, outside the project too; add the words you mean to allow, such as a file", i+1, entry.Typed()))
		} else if covered := entry.SkipsAsking(permission.Asklist{Entries: cfg.User.Ask}); covered != "" {
			warnings = append(warnings, fmt.Sprintf("permissions.allow entry %d, %s: it lets %s run without asking, under autopilot too", i+1, entry.Typed(), covered))
		}
	}
	if len(cfg.User.Allow) > 0 {
		warnings = append(warnings, pathWarnings(os.Getenv("PATH"), repositoryTop, homeOf)...)
	}
	return append(warnings, serverWarnings(cfg.MCPServers)...)
}

func serverWarnings(servers []MCPServer) []string {
	var warnings []string
	for _, s := range servers {
		if words := strings.Fields(s.Command); len(words) > 1 && !strings.Contains(words[0], "/") {
			warnings = append(warnings, fmt.Sprintf("mcp server %s: command holds a space, and Zest runs it as one program name, not as a shell line: put the words after the first in args", s.Name))
		}
		for _, arg := range s.Args {
			switch {
			case strings.HasPrefix(arg, "~"), strings.HasPrefix(arg, "$"):
				warnings = append(warnings, fmt.Sprintf("mcp server %s: the argument %s reaches the server as written, since no shell reads it: write the whole path", s.Name, Quote(arg)))
			case s.Dir == "" && (arg == "." || arg == ".." || strings.HasPrefix(arg, "./") || strings.HasPrefix(arg, "../")):
				warnings = append(warnings, fmt.Sprintf("mcp server %s: the argument %s is read from your home folder, where the server starts: write an absolute path, or set cwd", s.Name, Quote(arg)))
			}
		}
	}
	return warnings
}

const pathStandIn = "so a program there can stand in for an allowlisted command; Zest asks instead of using the allowlist for a command PATH looks for there first"

func pathWarnings(pathList string, repositoryTop func(string) (string, bool, error), homeOf func(string) (string, bool)) []string {
	if pathList == "" {
		return []string{"PATH is empty, so bash may look for commands in the folder they run in; Zest asks instead of using the allowlist"}
	}
	here, hereInfo, top, topInfo, err := checkedFolders(repositoryTop)
	var warnings []string
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("Zest can't check which PATH folders are inside the current folder or the git repository that holds it: %v", err))
	}
	for _, entry := range filepath.SplitList(pathList) {
		dir := permission.ExpandPathEntry(entry, homeOf)
		switch {
		case dir == "":
			warnings = append(warnings, "PATH has an empty entry, which means the folder a command runs in, "+pathStandIn)
		case !filepath.IsAbs(dir):
			warnings = append(warnings, fmt.Sprintf("PATH lists %q, a relative folder, %s", entry, pathStandIn))
		case err != nil:
		case within(dir, hereInfo):
			warnings = append(warnings, fmt.Sprintf("PATH lists %q, inside the current folder %s, %s", entry, here, pathStandIn))
		case within(dir, topInfo):
			warnings = append(warnings, fmt.Sprintf("PATH lists %q, inside the git repository %s that holds the current folder, %s", entry, top, pathStandIn))
		}
	}
	return warnings
}

func checkedFolders(repositoryTop func(string) (string, bool, error)) (here string, hereInfo fs.FileInfo, top string, topInfo fs.FileInfo, err error) {
	if here, err = os.Getwd(); err != nil {
		return "", nil, "", nil, err
	}
	if hereInfo, err = os.Stat(here); err != nil {
		return "", nil, "", nil, err
	}
	if top, _, err = repositoryTop(here); err != nil {
		return "", nil, "", nil, err
	}
	if topInfo, err = os.Stat(top); err != nil {
		return "", nil, "", nil, err
	}
	return here, hereInfo, top, topInfo, nil
}

func within(dir string, root fs.FileInfo) bool {
	for {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, root) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
