package main

import (
	"errors"
	"io"
	"io/fs"
	"os"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/loggers/trace"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const traceUsage = "write a debugging trace to Zest's logs folder"

func newTraceWriter(on bool, paths configs.Paths) (*trace.Writer, error) {
	if !on {
		return nil, nil
	}
	if err := configs.EnsureDir(paths.Logs()); err != nil {
		return nil, conversation.OwnErrorf("`--trace`: creating the logs folder: %w", err)
	}
	return trace.New(paths.Logs()), nil
}

func tracerOf(w *trace.Writer) contracts.Tracer {
	if w == nil {
		return nil
	}
	return w
}

func startTrace(w *trace.Writer, sessionID, model, provider, root string) error {
	if w == nil {
		return nil
	}
	if err := w.Start(sessionID, "zest_version", zestVersion, "model", model, "provider", provider, "root", root); err != nil {
		return conversation.OwnErrorf("`--trace`: %w", err)
	}
	return nil
}

func finishTrace(w *trace.Writer, stderr io.Writer, sanitizer contracts.Sanitizer) error {
	if w == nil {
		return nil
	}
	path := w.Path()
	if err := w.Close(); err != nil {
		return conversation.OwnErrorf("`--trace`: the trace file %s may be incomplete: %w", path, err)
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return conversation.OwnErrorf("`--trace`: %w", err)
	}
	return printNotice(stderr, "`--trace` wrote "+sanitizer.Sanitize(path)+"; it holds your prompts and the contents of the files the model read, so read it before you share it")
}

func forgetUnsavedTrace(w *trace.Writer, store *jsonl.Store, paths configs.Paths, sessionID string) error {
	if w == nil {
		return nil
	}
	saved, err := store.Exists(sessionID)
	if err != nil {
		return conversation.OwnErrorf("`--trace`: couldn't check whether the journal of session %s was saved, so its trace stays: %w", sessionID, err)
	}
	if saved {
		return nil
	}
	if err := removeTrace(paths, sessionID); err != nil {
		return conversation.OwnErrorf("`--trace`: deleting the trace of session %s, which was never saved: %w", sessionID, err)
	}
	return nil
}

func removeTrace(paths configs.Paths, sessionID string) error {
	return trace.Remove(paths.Logs(), sessionID)
}
