package otel

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	otelapi "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	exportTimeout = 5 * time.Second
	FlushTimeout  = 3 * time.Second
)

type Exporter struct {
	settings Settings
	where    string
	traces   *sdktrace.TracerProvider
	metrics  *sdkmetric.MeterProvider
	tracer   trace.Tracer
	inst     instruments
	failures atomic.Int64

	mu        sync.Mutex
	runs      map[string]trace.Span
	tools     map[string]toolSpan
	approvals map[string]approval
	closed    bool
}

type toolSpan struct {
	span   trace.Span
	source string
}

type approval struct {
	run    string
	source string
}

var _ contracts.Tracer = (*Exporter)(nil)

func New(ctx context.Context, s Settings) (*Exporter, error) {
	if s.Getenv == nil || s.OnFailure == nil {
		return nil, errNoFailureHandler
	}
	p, err := planFor(s)
	if err != nil || !p.on() {
		return nil, err
	}
	e := &Exporter{settings: s, where: p.destination(), runs: map[string]trace.Span{}, tools: map[string]toolSpan{}, approvals: map[string]approval{}}
	otelapi.SetLogger(logr.Discard())
	otelapi.SetErrorHandler(otelapi.ErrorHandlerFunc(e.failed))
	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(defaultServiceName), semconv.ServiceVersion(s.ServiceVersion)),
		resource.WithTelemetrySDK(),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, fmt.Errorf("telemetry: reading OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES: %w", err)
	}
	if p.traces.on {
		exp, err := otlptracehttp.New(ctx, traceOptions(s, p.traces)...)
		if err != nil {
			return nil, fmt.Errorf("telemetry: setting up the trace exporter: %w", err)
		}
		e.traces = sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	}
	if p.metrics.on {
		exp, err := otlpmetrichttp.New(ctx, metricOptions(s, p.metrics)...)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("telemetry: setting up the metric exporter: %w", err), e.shutdownTraces(ctx))
		}
		e.metrics = sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exp)), sdkmetric.WithResource(res))
	}
	e.tracer = e.newTracer()
	if e.inst, err = newInstruments(e.meter()); err != nil {
		return nil, errors.Join(fmt.Errorf("telemetry: %w", err), e.shutdownProviders(ctx))
	}
	return e, nil
}

func (e *Exporter) newTracer() trace.Tracer {
	opts := []trace.TracerOption{trace.WithInstrumentationVersion(e.settings.ServiceVersion), trace.WithSchemaURL(semconv.SchemaURL)}
	if e.traces == nil {
		return tracenoop.NewTracerProvider().Tracer(instrumentationName, opts...)
	}
	return e.traces.Tracer(instrumentationName, opts...)
}

func (e *Exporter) meter() metric.Meter {
	opts := []metric.MeterOption{metric.WithInstrumentationVersion(e.settings.ServiceVersion), metric.WithSchemaURL(semconv.SchemaURL)}
	if e.metrics == nil {
		return metricnoop.NewMeterProvider().Meter(instrumentationName, opts...)
	}
	return e.metrics.Meter(instrumentationName, opts...)
}

func traceOptions(s Settings, sig signal) []otlptracehttp.Option {
	opts := []otlptracehttp.Option{otlptracehttp.WithTimeout(exportTimeout), otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false})}
	if sig.url != "" {
		opts = append(opts, otlptracehttp.WithEndpointURL(sig.url))
	}
	if len(s.Headers) > 0 {
		opts = append(opts, otlptracehttp.WithHeaders(s.Headers))
	}
	return opts
}

func metricOptions(s Settings, sig signal) []otlpmetrichttp.Option {
	opts := []otlpmetrichttp.Option{otlpmetrichttp.WithTimeout(exportTimeout), otlpmetrichttp.WithRetry(otlpmetrichttp.RetryConfig{Enabled: false})}
	if sig.url != "" {
		opts = append(opts, otlpmetrichttp.WithEndpointURL(sig.url))
	}
	if len(s.Headers) > 0 {
		opts = append(opts, otlpmetrichttp.WithHeaders(s.Headers))
	}
	return opts
}

func (e *Exporter) failed(err error) {
	first := e.failures.Add(1) == 1
	detail := strings.Join(strings.Fields(err.Error()), " ")
	e.settings.OnFailure(fmt.Errorf("sending telemetry to %s failed, so some of it is lost; the session goes on: %s", e.where, detail), first)
}

func (e *Exporter) Shutdown(ctx context.Context) {
	e.mu.Lock()
	e.closed = true
	for id, t := range e.tools {
		unfinished(t.span)
		delete(e.tools, id)
	}
	for id, span := range e.runs {
		unfinished(span)
		delete(e.runs, id)
	}
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), FlushTimeout)
	defer cancel()
	if e.traces != nil {
		if err := e.traces.Shutdown(ctx); err != nil {
			e.failed(err)
		}
	}
	if e.metrics != nil {
		if err := e.metrics.Shutdown(ctx); err != nil {
			e.failed(err)
		}
	}
}

func (e *Exporter) shutdownTraces(ctx context.Context) error {
	if e.traces == nil {
		return nil
	}
	return e.traces.Shutdown(ctx)
}

func (e *Exporter) shutdownProviders(ctx context.Context) error {
	err := e.shutdownTraces(ctx)
	if e.metrics != nil {
		err = errors.Join(err, e.metrics.Shutdown(ctx))
	}
	return err
}
