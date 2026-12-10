package main

import (
	"io"

	"github.com/bezmoradi/zest/internal/adapters/frontends/jsonl"
	printsink "github.com/bezmoradi/zest/internal/adapters/frontends/print"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func newSanitizer() contracts.Sanitizer {
	return ansi.New()
}

func newSink(output string, stdout, stderr io.Writer, sanitizer contracts.Sanitizer) agentports.EventSink {
	if output == "jsonl" {
		return jsonl.New(jsonl.Config{Stdout: stdout, Stderr: stderr, Sanitizer: sanitizer})
	}
	return printsink.New(printsink.Config{Stdout: stdout, Stderr: stderr, Sanitizer: sanitizer})
}
