package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/loggers/slog"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	logName     = "zest.log"
	logMaxBytes = 10 << 20
)

func rotateLog(path string) (err error) {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return fmt.Errorf("opening the log's lock file: %w", unfollowed(path+".lock", err))
	}
	defer func() {
		if cerr := lock.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the log's lock file: %w", cerr))
		}
	}()
	if err := lockFile(lock); err != nil {
		return fmt.Errorf("locking the log's lock file: %w", err)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() < logMaxBytes {
		return nil
	}
	return os.Rename(path, path+".1")
}

func unfollowed(path string, err error) error {
	if errors.Is(err, syscall.ELOOP) {
		return fmt.Errorf("%s is a symbolic link, which Zest doesn't follow", path)
	}
	return err
}

func lockFile(f *os.File) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func openLog(ctx context.Context, cfg configs.Config, stderr io.Writer) (contracts.Logger, func() error, error) {
	if err := configs.MakeStatePrivate(cfg.Paths); err != nil {
		return nil, nil, fmt.Errorf("preparing the state folder: %w", err)
	}
	if err := configs.MakePrivateIfPresent(cfg.Paths.Config); err != nil {
		return nil, nil, fmt.Errorf("checking the config folder: %w", err)
	}
	return newLogger(ctx, cfg, stderr)
}

func newLogger(ctx context.Context, cfg configs.Config, stderr io.Writer) (contracts.Logger, func() error, error) {
	off := func(reason string, err error) (contracts.Logger, func() error, error) {
		if werr := printNotice(stderr, fmt.Sprintf("%s, logging is off: %v", reason, err)); werr != nil {
			return nil, nil, werr
		}
		return slog.New(io.Discard), func() error { return nil }, nil
	}
	paths := cfg.Paths
	if err := configs.EnsureDir(paths.Logs()); err != nil {
		return off("can't create the log folder", err)
	}
	path := filepath.Join(paths.Logs(), logName)
	if err := rotateLog(path); err != nil {
		return off("can't rotate the log file", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return off("can't open the log file", unfollowed(path, err))
	}
	if err := f.Chmod(0o600); err != nil {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, cerr)
		}
		return off("can't make the log file private", err)
	}
	logger := slog.New(f)
	sendLibraryLogTo(ctx, logger)
	return logger, func() error {
		muteLibraryLog()
		if err := f.Close(); err != nil {
			return fmt.Errorf("closing the log file %s: %w", path, err)
		}
		return nil
	}, nil
}

func logRunEnd(ctx context.Context, logger contracts.Logger, what, session string, end agentdomain.RunEnd) {
	args := []any{"session", session, "exit_code", end.ExitCode, "reason", end.Reason.String()}
	if end.Limit != agentdomain.LimitNone {
		args = append(args, "limit", string(end.Limit))
	}
	if end.Unsaved != "" {
		args = append(args, "unsaved", end.Unsaved)
	}
	logger.Info(ctx, what, args...)
}
