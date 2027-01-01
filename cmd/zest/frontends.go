package main

import (
	"io"
	"os"

	"github.com/bezmoradi/zest/internal/adapters/frontends/jsonl"
	printsink "github.com/bezmoradi/zest/internal/adapters/frontends/print"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/hiding"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

func newSanitizer() contracts.Sanitizer {
	return hiding.New(hiding.Config{Sanitizer: ansi.New(), Keys: keysRead.inProse, Mark: agentdomain.HiddenKey})
}

func newSink(output string, stdout, stderr io.Writer, sanitizer contracts.Sanitizer, configFlag string) agentports.EventSink {
	if output == "jsonl" {
		return jsonl.New(jsonl.Config{Stdout: stdout, Stderr: stderr, Sanitizer: sanitizer})
	}
	return printsink.New(printsink.Config{Stdout: stdout, Stderr: stderr, Sanitizer: sanitizer, Config: configFlag, ForModel: os.Getenv(execution.StartedByZest) != ""})
}
