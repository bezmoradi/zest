package configs

import (
	"fmt"
	"path/filepath"
)

const (
	runsConfigured = "runs programs the repository's own settings name, such as core.fsmonitor, core.pager and diff.external in .git/config, and its --output and --ext-diff options write files and run programs with plain words"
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

func Lint(cfg Config) []string {
	var warnings []string
	for _, key := range cfg.User.Ignored {
		warnings = append(warnings, fmt.Sprintf("%s has no effect: %s; remove it", key, removedKeys[key]))
	}
	for i, entry := range cfg.User.Allow {
		if len(entry.Words) == 0 {
			continue
		}
		first := filepath.Base(entry.Words[0])
		reason, ok := projectCodeWords[first]
		if !ok {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("permissions.allow entry %d, %s: %s %s, so this entry can run code the project or the model controls without asking", i+1, entry.String(), first, reason))
	}
	return warnings
}
