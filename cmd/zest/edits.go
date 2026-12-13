package main

import (
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/files/osroot"
	"github.com/bezmoradi/zest/internal/adapters/tools/edit"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const acceptEditsUsage = "apply edits without asking (protected paths still ask)"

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
	if real, ok := realPath(agents); ok && real != agents {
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
	if real, ok := realPath(home); ok && real != homes[0] {
		homes = append(homes, real)
	}
	for _, h := range homes {
		for dir := h; ; dir = filepath.Dir(dir) {
			if dir == root {
				return true
			}
			if info, err := os.Stat(dir); err == nil && os.SameFile(rootInfo, info) {
				return true
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return false
}

func acceptEditsRefused() error {
	return usageError{"--accept-edits can't be used here: " + permission.HomeRootReason}
}

func zestFolders(paths configs.Paths) []string {
	var dirs []string
	for _, dir := range []string{paths.Config, paths.State, paths.File} {
		if dir == "" {
			continue
		}
		dirs = append(dirs, dir)
		if real, ok := realPath(dir); ok && real != dir {
			dirs = append(dirs, real)
		}
	}
	return dirs
}

func realPath(path string) (string, bool) {
	rest := ""
	current := filepath.Clean(path)
	for {
		if real, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(real, rest), true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
}

func announceEditMode(sink agentports.EventSink, accepting bool) error {
	if !accepting {
		return nil
	}
	return sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: agentdomain.AcceptEditsResumedNotice})
}
