package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func withCommands(ws agentports.Workspace, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) agentports.Workspace {
	ws.DoorCommands = bash.NewDoorCommands(bashConfig(cfg, root, sh, sanitizer))
	ws.Hooks = hooksInUse(cfg)
	if len(ws.Hooks) == 0 {
		return ws
	}
	ws.HookRunner = bash.NewHooks(bashConfig(cfg, root, sh, sanitizer))
	ws.RootSpellings = rootSpellings(root, ws.Hooks)
	return ws
}

func hooksInUse(cfg configs.Config) []agentdomain.Hook {
	off := hooksOff()
	var hooks []agentdomain.Hook
	for _, h := range cfg.User.Hooks {
		if !slices.Contains(off, h.Event) {
			hooks = append(hooks, hookOf(h))
		}
	}
	return hooks
}

func hookOf(h configs.Hook) agentdomain.Hook {
	return agentdomain.Hook{Event: agentdomain.HookEvent(h.Event), Command: h.Command, Timeout: h.Timeout, Tools: h.Tools, Parallel: h.Parallel}
}

func hooksOff() []string {
	switch os.Getenv(execution.StartedByHook) {
	case "":
		return nil
	case configs.HookBeforeTool:
		return []string{configs.HookBeforeTool, configs.HookAfterTool, configs.HookTurnEnd}
	}
	return []string{configs.HookAfterTool, configs.HookTurnEnd}
}

func hookNotices(cfg configs.Config, root string, inContainer bool) []string {
	off := hooksOff()
	var silenced []string
	for _, event := range off {
		if slices.ContainsFunc(cfg.User.Hooks, func(h configs.Hook) bool { return h.Event == event }) {
			silenced = append(silenced, event)
		}
	}
	warnings := hookWarnings(cfg, root, inContainer, off)
	if len(silenced) == 0 {
		return warnings
	}
	notice := fmt.Sprintf("a hook started this Zest, as %s=%s says, so your %s hooks don't run in it", execution.StartedByHook, os.Getenv(execution.StartedByHook), configs.PlainList(silenced))
	return append([]string{notice}, warnings...)
}

func hookWarnings(cfg configs.Config, root string, inContainer bool, off []string) []string {
	names := ownToolNames()
	for _, tool := range cfg.User.Tools {
		names = append(names, tool.Name)
	}
	var warnings, broken []string
	for i, h := range cfg.User.Hooks {
		if slices.Contains(off, h.Event) {
			continue
		}
		where := fmt.Sprintf("hooks entry %d (%s)", i+1, h.Event)
		for _, tool := range h.Tools {
			if !permission.ValidToolName(tool) {
				warnings = append(warnings, fmt.Sprintf("%s never runs for the tool %q: a tool's name holds only letters, digits, _ and -, and patterns don't work, so list each tool by its own name", where, tool))
				continue
			}
			same := func(name string) bool { return strings.EqualFold(name, tool) }
			if at := slices.IndexFunc(names, same); at >= 0 && !slices.Contains(names, tool) {
				warnings = append(warnings, fmt.Sprintf("%s never runs for the tool %q: Zest's tool is named %q, and capital letters count", where, tool, names[at]))
			}
		}
		if h.ShellLine != "" || inContainer {
			continue
		}
		if why := missingProgram(h.Command[0], root); why != "" {
			warnings = append(warnings, where+" can't run: "+why+hookConsequence(h.Event))
			broken = append(broken, strconv.Itoa(i+1))
		}
	}
	if len(broken) > 0 {
		warnings = append(warnings, brokenHookRemedy(cfg, broken))
	}
	return warnings
}

func brokenHookRemedy(cfg configs.Config, numbers []string) string {
	path, remove := cfg.Paths.UserConfig(), configCommand(cfg, "remove")
	if len(numbers) == 1 {
		return fmt.Sprintf("correct hooks entry %s in %s, or remove it with `%s hooks %s`", numbers[0], path, remove, numbers[0])
	}
	return fmt.Sprintf("correct hooks entries %s in %s, or remove them, the last one first, with `%s hooks <number>`", conversation.JoinAnd(numbers), path, remove)
}

func hookConsequence(event string) string {
	if event == configs.HookBeforeTool {
		return ", so it blocks every call it covers"
	}
	return ""
}

func missingProgram(program, root string) string {
	switch {
	case strings.HasPrefix(program, "~"):
		return fmt.Sprintf("its program %s wasn't found, since only a shell expands ~: write the whole path", program)
	case filepath.IsAbs(program):
	case !strings.Contains(program, "/"):
		if _, err := exec.LookPath(program); errors.Is(err, exec.ErrNotFound) {
			return fmt.Sprintf("its program %s wasn't found on PATH", program)
		}
		return ""
	case root == "":
		return ""
	default:
		program = filepath.Join(root, program)
	}
	info, err := os.Stat(program)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("its program %s wasn't found", program)
	case err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 == 0:
		return fmt.Sprintf("its program %s isn't executable: chmod +x makes it so", program)
	}
	return ""
}

func rootSpellings(root string, hooks []agentdomain.Hook) []string {
	spellings := []string{root}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return spellings
	}
	add := func(spelling string) {
		if !slices.Contains(spellings, spelling) {
			spellings = append(spellings, spelling)
		}
	}
	add(resolved)
	for _, word := range agentdomain.AbsoluteCommandPaths(hooks) {
		if spelling, ok := rootSpellingIn(resolved, word); ok {
			add(spelling)
		}
	}
	return spellings
}

func rootSpellingIn(resolvedRoot, word string) (string, bool) {
	existing := word
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", false
		}
		existing = parent
	}
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", false
	}
	if resolved == resolvedRoot {
		return existing, true
	}
	rest, ok := strings.CutPrefix(resolved, strings.TrimSuffix(resolvedRoot, "/")+"/")
	if !ok {
		return "", false
	}
	spelling, ok := strings.CutSuffix(existing, "/"+rest)
	if !ok || spelling == "" {
		return "", false
	}
	if again, err := filepath.EvalSymlinks(spelling); err != nil || again != resolvedRoot {
		return "", false
	}
	return spelling, true
}
