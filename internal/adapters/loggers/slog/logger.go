package slog

import (
	"context"
	"io"
	"log/slog"
	"os"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

type logger struct {
	logger *slog.Logger
}

var _ contracts.Logger = logger{}

func New(w io.Writer) contracts.Logger {
	return logger{logger: slog.New(slog.NewTextHandler(w, nil))}
}

func (l logger) Info(ctx context.Context, message string, args ...any) {
	l.logger.InfoContext(ctx, message, args...)
}

func (l logger) Warn(ctx context.Context, message string, args ...any) {
	l.logger.WarnContext(ctx, message, args...)
}

func (l logger) Error(ctx context.Context, message string, args ...any) {
	l.logger.ErrorContext(ctx, message, args...)
}

func (l logger) Fatal(err error) {
	l.logger.Error(err.Error())
	os.Exit(1)
}
