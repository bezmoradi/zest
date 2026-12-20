package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func withCommands(ws agentports.Workspace, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) agentports.Workspace {
	ws.DoorCommands = bash.NewDoorCommands(bashConfig(cfg, root, sh, sanitizer))
	if len(cfg.User.Hooks) == 0 {
		return ws
	}
	for _, h := range cfg.User.Hooks {
		ws.Hooks = append(ws.Hooks, agentdomain.Hook{Event: agentdomain.HookEvent(h.Event), Command: h.Command, Timeout: h.Timeout, Tools: h.Tools, Parallel: h.Parallel})
	}
	ws.HookRunner = bash.NewHooks(bashConfig(cfg, root, sh, sanitizer))
	ws.RootSpellings = rootSpellings(root, ws.Hooks)
	return ws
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
