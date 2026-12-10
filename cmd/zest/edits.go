package main

import (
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

func newEditTool(root string, sanitizer contracts.Sanitizer) agentports.Tool {
	return edit.New(edit.Config{Files: newFileEditor(), Sanitizer: sanitizer, SessionRoot: root})
}

func announceEditMode(sink agentports.EventSink, accepting bool) error {
	if !accepting {
		return nil
	}
	return sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: agentdomain.AcceptEditsResumedNotice})
}
