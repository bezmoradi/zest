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
	autopilotUsage         = "run commands and edits without asking (risky ones ask)"
	readOnlyUsage          = "let the model use only tools that can't change anything"
	readOnlyWhat           = ": the model can only read, search and explore; no command, edit, command tool, MCP tool or hook runs."
	readOnlyFlagNotice     = "read-only mode is on, as --read-only says" + readOnlyWhat
	readOnlyConfigNotice   = "read-only mode is on, as agent.read_only in the config file says" + readOnlyWhat
	readOnlyLeftNotice     = "read-only mode is on, as the session was left" + readOnlyWhat
	autopilotUnderReadOnly = ", but read-only mode wins, so autopilot has nothing to let through while it is on."
	autopilotFlagNotice    = "--autopilot is on: commands and edits run without asking, except the few autopilot still asks for, so the model can change files and run most commands with your permissions."
	autopilotConfigNotice  = "autopilot is on, as agent.autopilot in the config file says: commands and edits run without asking, except the few autopilot still asks for, so the model can change files and run most commands with your permissions."
	autopilotHomeNotice    = "agent.autopilot is true in the config file, but autopilot stays off: " + permission.HomeRootReason
	homeFolderNotice       = "this folder is your home folder or holds it: every command and edit asks here, autopilot stays off and /undo has no snapshots. Start Zest in a project folder"
)

func flagOrConfig(flag, set, configured bool) bool {
	if set {
		return flag
	}
	return configured
}

func autopilotAt(auto, set, home bool) (bool, string, error) {
	if auto && home && set {
		return false, "", autopilotRefused()
	}
	on, notice := configuredAutopilot(auto, home)
	return on, notice, nil
}

func configuredAutopilot(on, home bool) (bool, string) {
	if on && home {
		return false, autopilotHomeNotice
	}
	return on, ""
}

func autopilotNotice(set, readOnly bool) string {
	switch {
	case readOnly && set:
		return "--autopilot is on" + autopilotUnderReadOnly
	case readOnly:
		return "autopilot is on, as agent.autopilot in the config file says" + autopilotUnderReadOnly
	case set:
		return autopilotFlagNotice
	}
	return autopilotConfigNotice
}

func readOnlyNotice(set, configured bool) string {
	switch {
	case set:
		return readOnlyFlagNotice
	case configured:
		return readOnlyConfigNotice
	}
	return readOnlyLeftNotice
}

func newFileEditor() executionports.FileEditor {
	return osroot.New()
}

func newEditTool(root string, sanitizer contracts.Sanitizer, paths configs.Paths) agentports.Tool {
	return edit.New(edit.Config{Files: newFileEditor(), Sanitizer: sanitizer, SessionRoot: root, Guarded: personalAgents(paths.UserHome), ZestFolders: zestFolders(paths)})
}

func personalAgents(home string) []string {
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
