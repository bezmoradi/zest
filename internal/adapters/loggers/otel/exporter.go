package otel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/go-logr/logr"
	otelapi "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/sdk"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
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
	sdkName       = "opentelemetry"
)

type Exporter struct {
	settings Settings
	plan     plan
	traces   *sdktrace.TracerProvider
	metrics  *sdkmetric.MeterProvider
	tracer   trace.Tracer
	inst     instruments
	failures atomic.Int64
	exiting  atomic.Bool

	mu             sync.Mutex
	sessions       map[string]trace.Span
	runs           map[string]runSpan
	tools          map[callKey]toolSpan
	approvals      map[callKey]string
	doors          map[string]map[extensionRunKey][]doorEvent
	extensionChats map[string][]trace.SpanContext
	endedTools     map[string]map[string]trace.SpanContext
}

type runSpan struct {
	span         trace.Span
	conversation string
	tools        map[string]string
	usage        *runUsage
}

type runUsage struct {
	input, output, cacheRead, cacheWrite int64
}

type callKey struct {
	run, call string
}

type toolSpan struct {
	span         trace.Span
	tool, source string
}

var _ contracts.Tracer = (*Exporter)(nil)

func New(ctx context.Context, s Settings) (*Exporter, error) {
	p, err := planFor(s)
	if err != nil || !p.on() {
		return nil, err
	}
	e := &Exporter{settings: s, plan: p, sessions: map[string]trace.Span{}, runs: map[string]runSpan{}, tools: map[callKey]toolSpan{}, approvals: map[callKey]string{}, doors: map[string]map[extensionRunKey][]doorEvent{}, extensionChats: map[string][]trace.SpanContext{}, endedTools: map[string]map[string]trace.SpanContext{}}
	otelapi.SetLogger(logr.Discard())
	otelapi.SetErrorHandler(otelapi.ErrorHandlerFunc(func(err error) { e.failed(p.destinations(), err) }))
	res, err := resource.New(ctx,
		resource.WithSchemaURL(semconv.SchemaURL),
		resource.WithAttributes(
			semconv.ServiceName(defaultServiceName), semconv.ServiceVersion(s.ServiceVersion), semconv.ServiceInstanceID(uuid.New().String()),
			semconv.TelemetrySDKName(sdkName), semconv.TelemetrySDKLanguageGo, semconv.TelemetrySDKVersion(sdk.Version()),
		),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, SettingError("telemetry: reading OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES: " + err.Error())
	}
	if p.traces.on {
		client, err := collectorClient(s, tracesSignal)
		if err != nil {
			return nil, err
		}
		exp, err := otlptracehttp.New(ctx, traceOptions(s, p.traces, client)...)
		if err != nil {
			return nil, fmt.Errorf("telemetry: setting up the trace exporter: %w", err)
		}
		e.traces = sdktrace.NewTracerProvider(sdktrace.WithBatcher(spanExporter{exp, e, p.traces.shownURL}), sdktrace.WithResource(res))
	}
	if p.metrics.on {
		client, err := collectorClient(s, metricsSignal)
		if err != nil {
			return nil, errors.Join(err, e.shutdownTraces(ctx))
		}
		exp, err := otlpmetrichttp.New(ctx, metricOptions(s, p.metrics, client)...)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("telemetry: setting up the metric exporter: %w", err), e.shutdownTraces(ctx))
		}
		e.metrics = sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter{exp, e, p.metrics.shownURL})), sdkmetric.WithResource(res))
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

func traceOptions(s Settings, sig signal, client *http.Client) []otlptracehttp.Option {
	opts := []otlptracehttp.Option{otlptracehttp.WithHTTPClient(client), otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false})}
	if sig.url != "" {
		opts = append(opts, otlptracehttp.WithEndpointURL(sig.url))
	}
	if len(s.Headers) > 0 {
		opts = append(opts, otlptracehttp.WithHeaders(s.Headers))
	}
	return opts
}

func metricOptions(s Settings, sig signal, client *http.Client) []otlpmetrichttp.Option {
	opts := []otlpmetrichttp.Option{otlpmetrichttp.WithHTTPClient(client), otlpmetrichttp.WithRetry(otlpmetrichttp.RetryConfig{Enabled: false})}
	if sig.url != "" {
		opts = append(opts, otlpmetrichttp.WithEndpointURL(sig.url))
	}
	if len(s.Headers) > 0 {
		opts = append(opts, otlpmetrichttp.WithHeaders(s.Headers))
	}
	return opts
}

type spanExporter struct {
	sdktrace.SpanExporter
	e   *Exporter
	url string
}

func (x spanExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	if err := x.SpanExporter.ExportSpans(ctx, spans); err != nil {
		x.e.failed(x.url, err)
	}
	return nil
}

type metricExporter struct {
	sdkmetric.Exporter
	e   *Exporter
	url string
}

func (x metricExporter) Export(ctx context.Context, rm *metricdata.ResourceMetrics) error {
	if err := x.Exporter.Export(ctx, rm); err != nil {
		x.e.failed(x.url, err)
	}
	return nil
}

func (e *Exporter) FromEnvironment() string { return e.plan.fromEnvironment() }

func plainFailure(err error) string {
	detail := strings.Join(strings.Fields(err.Error()), " ")
	unanswered, noAnswer := errors.AsType[*url.Error](err)
	switch {
	case errors.Is(err, context.DeadlineExceeded), noAnswer && unanswered.Timeout():
		return "nothing answered in time"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "it closed the connection without an answer"
	case strings.Contains(detail, "connection refused"):
		return "nothing accepted the connection there"
	case strings.Contains(detail, "no such host"):
		return "the host wasn't found"
	case strings.Contains(detail, "malformed HTTP response"):
		return "it doesn't answer over HTTP there; a collector's gRPC port, usually 4317, takes no OTLP over HTTP, whose port is usually 4318"
	case !noAnswer && strings.Contains(detail, "retry-able request failure"):
		return "it was too busy or not ready (HTTP 429, 502, 503 or 504)"
	case strings.Contains(detail, "401 Unauthorized"), strings.Contains(detail, "403 Forbidden"):
		return detail + "; telemetry.headers in the config file, or " + envHeaders + ", carries the key it wants"
	case redirected(detail):
		return detail + "; Zest follows no redirect, so name the collector's own address as the endpoint"
	}
	return detail
}

func (e *Exporter) failed(where string, err error) {
	first := e.failures.Add(1) == 1
	detail := plainFailure(err)
	if e.sentThroughProxy(err) {
		where += " through the proxy the environment names"
	}
	if e.exiting.Load() {
		e.settings.OnFailure(fmt.Errorf("sending telemetry to %s failed as Zest exited, so some of it is lost: %s", where, detail), first)
		return
	}
	e.settings.OnFailure(fmt.Errorf("sending telemetry to %s failed, so some of it is lost; the session goes on: %s", where, detail), first)
}

func (e *Exporter) sentThroughProxy(err error) bool {
	unanswered, ok := errors.AsType[*url.Error](err)
	if !ok {
		return false
	}
	req, err := http.NewRequest(http.MethodPost, unanswered.URL, nil)
	if err != nil {
		return false
	}
	proxy, err := e.settings.Proxy(req)
	return err == nil && proxy != nil
}

func (e *Exporter) Shutdown(ctx context.Context) {
	e.mu.Lock()
	e.exiting.Store(true)
	for key, t := range e.tools {
		unfinished(t.span, keyToolOutcome.String(outcomeUnknown), semconv.ErrorTypeKey.String(outcomeUnknown))
		e.countToolCall(t.tool, t.source, outcomeUnknown)
		delete(e.tools, key)
	}
	for id, r := range e.runs {
		unfinished(r.span, append(r.usage.attributes(), semconv.ErrorTypeKey.String(errorExited))...)
		delete(e.runs, id)
	}
	for id, span := range e.sessions {
		span.End()
		delete(e.sessions, id)
	}
	e.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	var wg sync.WaitGroup
	if e.traces != nil {
		wg.Go(func() { e.flush(ctx, e.plan.traces.shownURL, e.traces.Shutdown) })
	}
	if e.metrics != nil {
		wg.Go(func() { e.flush(ctx, e.plan.metrics.shownURL, e.metrics.Shutdown) })
	}
	wg.Wait()
}

func (e *Exporter) flush(ctx context.Context, where string, shutdown func(context.Context) error) {
	ctx, cancel := context.WithTimeout(ctx, FlushTimeout)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		e.failed(where, err)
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
