package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/loggers/slog"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func newLogger(paths configs.Paths, stderr io.Writer) (contracts.Logger, func()) {
	if err := configs.EnsureDir(paths.Logs()); err != nil {
		_, _ = fmt.Fprintf(stderr, "zest: can't create the log folder, logging is off: %v\n", err)
		return slog.New(io.Discard), func() {}
	}
	f, err := os.OpenFile(filepath.Join(paths.Logs(), "zest.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "zest: can't open the log file, logging is off: %v\n", err)
		return slog.New(io.Discard), func() {}
	}
	_ = f.Chmod(0o600)
	return slog.New(f), func() { _ = f.Close() }
}
