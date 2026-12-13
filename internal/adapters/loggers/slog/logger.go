package slog

import (
	"context"
	"io"
	"log/slog"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

type logger struct {
	logger *slog.Logger
}

var _ contracts.Logger = logger{}

func New(w io.Writer) contracts.Logger {
	return logger{logger: slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: inUTC}))}
}

func inUTC(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
		a.Value = slog.TimeValue(a.Value.Time().UTC())
	}
	return a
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
