package main

import (
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/files/osroot"
	"github.com/bezmoradi/zest/internal/adapters/tools/edit"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
)

const acceptEditsUsage = "apply edits inside the project without asking, except protected paths, for this invocation"

func newFileEditor() executionports.FileEditor {
	return osroot.New()
}

func newEditTool(root string, sanitizer contracts.Sanitizer, paths configs.Paths) agentports.Tool {
	return edit.New(edit.Config{Files: newFileEditor(), Sanitizer: sanitizer, SessionRoot: root, Guarded: zestFolders(paths)})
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
