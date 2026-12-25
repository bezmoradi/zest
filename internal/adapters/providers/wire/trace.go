package wire

import (
	"context"
	"encoding/json/jsontext"

	"github.com/bezmoradi/zest/internal/core/contracts"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Trace struct {
	tracer   contracts.Tracer
	hideKeys func(text string) string
}

func NewTrace(tracer contracts.Tracer, hideKeys func(text string) string) Trace {
	return Trace{tracer: tracer, hideKeys: hideKeys}
}

func (t Trace) Write(scope domain.TraceScope, kind string, fields ...any) {
	if t.tracer == nil {
		return
	}
	t.tracer.Trace(kind, append(scope.Fields(), fields...)...)
}

func (t Trace) Request(scope domain.TraceScope, attempt int, body []byte) {
	if t.tracer == nil {
		return
	}
	t.Write(scope, "request", "attempt", attempt, "body", jsontext.Value(t.hideKeys(string(body))))
}

func LoggerOrSilent(logger contracts.Logger) contracts.Logger {
	if logger == nil {
		return silentLogger{}
	}
	return logger
}

type silentLogger struct{}

func (silentLogger) Error(context.Context, string, ...any) {}
func (silentLogger) Info(context.Context, string, ...any)  {}
func (silentLogger) Warn(context.Context, string, ...any)  {}
