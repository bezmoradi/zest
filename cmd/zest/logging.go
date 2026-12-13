package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/loggers/slog"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func newLogger(paths configs.Paths, stderr io.Writer) (contracts.Logger, func() error, error) {
	off := func(reason string, err error) (contracts.Logger, func() error, error) {
		if werr := printNotice(stderr, fmt.Sprintf("%s, logging is off: %v", reason, err)); werr != nil {
			return nil, nil, werr
		}
		return slog.New(io.Discard), func() error { return nil }, nil
	}
	if err := configs.EnsureDir(paths.Logs()); err != nil {
		return off("can't create the log folder", err)
	}
	path := filepath.Join(paths.Logs(), "zest.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return off("can't open the log file", err)
	}
	if err := f.Chmod(0o600); err != nil {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, cerr)
		}
		return off("can't make the log file private", err)
	}
	return slog.New(f), func() error {
		if err := f.Close(); err != nil {
			return fmt.Errorf("closing the log file %s: %w", path, err)
		}
		return nil
	}, nil
}
