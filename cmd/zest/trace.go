package main

import (
	"fmt"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/loggers/trace"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const traceUsage = "write a debugging trace to Zest's logs folder"

func newTraceWriter(on bool, paths configs.Paths) (*trace.Writer, error) {
	if !on {
		return nil, nil
	}
	if err := configs.EnsureDir(paths.Logs()); err != nil {
		return nil, fmt.Errorf("--trace: creating the logs folder: %w", err)
	}
	return trace.New(paths.Logs()), nil
}

func tracerOf(w *trace.Writer) contracts.Tracer {
	if w == nil {
		return nil
	}
	return w
}

func agentTracerOf(w *trace.Writer) agentports.Tracer {
	if w == nil {
		return nil
	}
	return w
}

func startTrace(w *trace.Writer, sessionID, model, provider, root string) error {
	if w == nil {
		return nil
	}
	if err := w.Start(sessionID, "zest_version", VERSION, "model", model, "provider", provider, "root", root); err != nil {
		return fmt.Errorf("--trace: %w", err)
	}
	return nil
}

func finishTrace(w *trace.Writer) error {
	if w == nil {
		return nil
	}
	path := w.Path()
	if err := w.Close(); err != nil {
		return fmt.Errorf("--trace: the trace file %s may be incomplete: %w", path, err)
	}
	return nil
}

func removeTrace(paths configs.Paths, sessionID string) error {
	return trace.Remove(paths.Logs(), sessionID)
}
