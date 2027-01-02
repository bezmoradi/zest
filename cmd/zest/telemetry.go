package main

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/loggers/otel"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

type telemetry struct {
	exporter *otel.Exporter
	notices  *telemetryNotices
}

type telemetryNotices struct {
	mu        sync.Mutex
	stderr    io.Writer
	sanitizer contracts.Sanitizer
	logger    contracts.Logger
	sink      agentports.EventSink
}

func startTelemetry(ctx context.Context, cfg configs.Config, stderr io.Writer, sanitizer contracts.Sanitizer, logger contracts.Logger) (*telemetry, error) {
	if cfg.Telemetry.Off {
		return nil, nil
	}
	notices := &telemetryNotices{stderr: stderr, sanitizer: sanitizer, logger: logger}
	settings := otel.Settings{
		Endpoint:       cfg.Telemetry.Endpoint,
		Headers:        cfg.Telemetry.Headers,
		IncludeContent: cfg.Telemetry.IncludeContent,
		ServiceVersion: zestVersion,
		Getenv:         os.Getenv,
		OnFailure:      notices.failed,
		Proxy:          configs.Proxy,
	}
	exporter, err := otel.New(ctx, settings)
	if err != nil || exporter == nil {
		return nil, err
	}
	if source := exporter.FromEnvironment(); source != "" {
		if err := printNotice(stderr, sanitizer.Sanitize(source+"; OTEL_SDK_DISABLED=true turns that off")); err != nil {
			return nil, err
		}
	}
	return &telemetry{exporter: exporter, notices: notices}, nil
}

func telemetryExit(err error) int {
	if _, setting := errors.AsType[otel.SettingError](err); setting {
		return agentdomain.ExitUsage
	}
	return agentdomain.ExitError
}

func (n *telemetryNotices) failed(err error, first bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	text := "telemetry: " + err.Error()
	n.logger.Warn(context.Background(), "telemetry export failed", "error", err.Error())
	if !first {
		return
	}
	if n.sink != nil {
		if serr := n.sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: text}); serr == nil {
			return
		}
	}
	if werr := printNotice(n.stderr, n.sanitizer.Sanitize(text)); werr != nil {
		n.logger.Warn(context.Background(), "telemetry notice not shown", "error", werr.Error())
	}
}

func (t *telemetry) showIn(sink agentports.EventSink) func() {
	if t == nil {
		return func() {}
	}
	t.notices.mu.Lock()
	t.notices.sink = sink
	t.notices.mu.Unlock()
	return func() {
		t.notices.mu.Lock()
		t.notices.sink = nil
		t.notices.mu.Unlock()
	}
}

func (t *telemetry) finish(ctx context.Context) {
	if t != nil {
		t.exporter.Shutdown(ctx)
	}
}

func (t *telemetry) tracer(file contracts.Tracer) contracts.Tracer {
	if t == nil {
		return file
	}
	if file == nil {
		return t.exporter
	}
	return bothTracers{file, t.exporter}
}

type bothTracers [2]contracts.Tracer

func (b bothTracers) Trace(kind string, fields ...any) {
	for _, t := range b {
		t.Trace(kind, fields...)
	}
}
