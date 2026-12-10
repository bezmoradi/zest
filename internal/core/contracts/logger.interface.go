package contracts

import "context"

type Logger interface {
	Error(ctx context.Context, message string, args ...any)
	Fatal(err error)
	Info(ctx context.Context, message string, args ...any)
	Warn(ctx context.Context, message string, args ...any)
}
