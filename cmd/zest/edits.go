package main

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/files/osroot"
	"github.com/bezmoradi/zest/internal/adapters/tools/edit"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	autopilotUsage = "run commands and edits without asking (risky ones ask)"
	readOnlyUsage  = "offer only tools that can't change anything"
	readOnlyNotice = "read-only mode is on: the model can only read, search and explore; no command, edit, command tool, MCP tool or hook runs."
)

func newFileEditor() executionports.FileEditor {
	return osroot.New()
}

func newEditTool(root string, sanitizer contracts.Sanitizer, paths configs.Paths) agentports.Tool {
	return edit.New(edit.Config{Files: newFileEditor(), Sanitizer: sanitizer, SessionRoot: root, Guarded: personalAgents(), ZestFolders: zestFolders(paths)})
}

func personalAgents() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	agents := filepath.Join(home, ".agents")
	dirs := []string{agents}
	if real, ok := contain.RealPath(agents); ok && real != agents {
		dirs = append(dirs, real)
	}
	return dirs
}

func rootHoldsHome(root string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return true
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return true
	}
	homes := []string{filepath.Clean(home)}
	if real, ok := contain.RealPath(home); ok && real != homes[0] {
		homes = append(homes, real)
	}
	return slices.ContainsFunc(homes, func(h string) bool { return contain.Within(root, h) || contain.UnderByIdentity(h, rootInfo) })
}

func autopilotRefused() error {
	return usageError{"--autopilot can't be used here: " + permission.HomeRootReason}
}

func zestFolders(paths configs.Paths) []string {
	var dirs []string
	for _, dir := range []string{paths.Config, paths.State, paths.File} {
		if dir == "" {
			continue
		}
		dirs = append(dirs, dir)
		if real, ok := contain.RealPath(dir); ok && real != dir {
			dirs = append(dirs, real)
		}
	}
	return dirs
}
