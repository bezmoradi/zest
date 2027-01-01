package main

import (
	"fmt"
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
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	autopilotUsage      = "run commands and edits without asking (risky ones ask)"
	readOnlyUsage       = "let the model run no command and edit none of your files"
	readOnlyFormat      = "read-only mode is on%s: no commands, no file changes"
	autopilotFlagNotice = "`--autopilot` is on"
	autopilotHomeNotice = "autopilot stays off here, though the config file turns it on: " + permission.HomeRootReason
	homeFolderNotice    = "this folder is your home folder or holds it: reads and searches ask here, autopilot stays off and `/undo` has no snapshots. Start Zest in a project folder"
	homeAutopilotNotice = "this folder is your home folder or holds it: reads and searches ask here while autopilot is off, and `/undo` has no snapshots. Start Zest in a project folder"
)

func flagOrConfig(flag, set, configured bool) bool {
	if set {
		return flag
	}
	return configured
}

func homeRefusesAutopilot(home bool, kinds asks.Set) bool {
	return home && kinds.Has(asks.DeleteOutside)
}

func homeNoticeWith(kinds asks.Set) string {
	if homeRefusesAutopilot(true, kinds) {
		return homeFolderNotice
	}
	return homeAutopilotNotice
}

func autopilotAt(auto, set, refused bool) (bool, string, error) {
	if auto && refused && set {
		return false, "", autopilotRefused()
	}
	on, notice := configuredAutopilot(auto, refused)
	return on, notice, nil
}

func configuredAutopilot(on, refused bool) (bool, string) {
	if on && refused {
		return false, autopilotHomeNotice
	}
	return on, ""
}

func autopilotNotice(set bool) string {
	if set {
		return autopilotFlagNotice
	}
	return permission.AutopilotOnNotice
}

func readOnlyNotice(set, configured bool) string {
	from := " (as the session was left)"
	switch {
	case set:
		from = " (`--read-only`)"
	case configured:
		from = ""
	}
	return fmt.Sprintf(readOnlyFormat, from)
}

func newFileEditor() executionports.FileEditor {
	return osroot.New()
}

func newEditTool(root string, sanitizer contracts.Sanitizer, paths configs.Paths) agentports.Tool {
	return edit.New(edit.Config{Files: newFileEditor(), Sanitizer: sanitizer, SessionRoot: root, Guarded: personalAgents(paths.UserHome), ZestFolders: zestFolders(paths)})
}

func personalAgents(home string) []string {
	return contain.Spellings(filepath.Join(home, ".agents"))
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
	return slices.ContainsFunc(contain.Spellings(filepath.Clean(home)), func(h string) bool { return contain.Holds(root, rootInfo, h) })
}

func autopilotRefused() error {
	return usageError{"`--autopilot` can't be used here: " + permission.HomeRootReason}
}

func zestFolders(paths configs.Paths) []string {
	var dirs []string
	for _, dir := range []string{paths.Config, paths.State, paths.File} {
		if dir == "" {
			continue
		}
		dirs = append(dirs, contain.Spellings(dir)...)
	}
	return dirs
}
