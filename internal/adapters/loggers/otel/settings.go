package otel

import (
	"fmt"
	"net/url"
	"strings"
)

const (
	envSDKDisabled      = "OTEL_SDK_DISABLED"
	envEndpoint         = "OTEL_EXPORTER_OTLP_ENDPOINT"
	envTracesEndpoint   = "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
	envMetricsEndpoint  = "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"
	envProtocol         = "OTEL_EXPORTER_OTLP_PROTOCOL"
	envTracesProtocol   = "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"
	envMetricsProtocol  = "OTEL_EXPORTER_OTLP_METRICS_PROTOCOL"
	envTracesExporter   = "OTEL_TRACES_EXPORTER"
	envMetricsExporter  = "OTEL_METRICS_EXPORTER"
	protocolHTTP        = "http/protobuf"
	exporterOTLP        = "otlp"
	exporterNone        = "none"
	tracesPath          = "v1/traces"
	metricsPath         = "v1/metrics"
	defaultServiceName  = "zest"
	instrumentationName = "github.com/bezmoradi/zest"
)

type Settings struct {
	Endpoint       string
	Headers        map[string]string
	IncludeContent bool
	ServiceVersion string
	Getenv         func(string) string
	OnFailure      func(err error, first bool)
}

type signal struct {
	on       bool
	url      string
	shownURL string
}

type plan struct {
	traces  signal
	metrics signal
}

func (p plan) on() bool { return p.traces.on || p.metrics.on }

func (p plan) destinations() string {
	switch {
	case p.traces.on && p.metrics.on:
		return p.traces.shownURL + " and " + p.metrics.shownURL
	case p.traces.on:
		return p.traces.shownURL
	}
	return p.metrics.shownURL
}

func planFor(s Settings) (plan, error) {
	getenv := s.Getenv
	if strings.EqualFold(strings.TrimSpace(getenv(envSDKDisabled)), "true") {
		return plan{}, nil
	}
	for _, name := range []string{envProtocol, envTracesProtocol, envMetricsProtocol} {
		if v := strings.TrimSpace(getenv(name)); v != "" && v != protocolHTTP {
			return plan{}, fmt.Errorf("%s is %q; Zest sends telemetry only as OTLP over HTTP with protobuf, %q", name, v, protocolHTTP)
		}
	}
	traces, err := signalFor(s, getenv, envTracesExporter, envTracesEndpoint, tracesPath)
	if err != nil {
		return plan{}, err
	}
	metrics, err := signalFor(s, getenv, envMetricsExporter, envMetricsEndpoint, metricsPath)
	if err != nil {
		return plan{}, err
	}
	return plan{traces: traces, metrics: metrics}, nil
}

func signalFor(s Settings, getenv func(string) string, exporterVar, endpointVar, path string) (signal, error) {
	switch v := strings.TrimSpace(getenv(exporterVar)); v {
	case "", exporterOTLP:
	case exporterNone:
		return signal{}, nil
	default:
		return signal{}, fmt.Errorf("%s is %q; Zest exports only %q or %q", exporterVar, v, exporterOTLP, exporterNone)
	}
	if s.Endpoint != "" {
		url := JoinPath(s.Endpoint, path)
		return signal{on: true, url: url, shownURL: url}, nil
	}
	if v := strings.TrimSpace(getenv(endpointVar)); v != "" {
		return signal{on: true, shownURL: withoutUserinfo(v)}, nil
	}
	if v := strings.TrimSpace(getenv(envEndpoint)); v != "" {
		return signal{on: true, shownURL: withoutUserinfo(JoinPath(v, path))}, nil
	}
	return signal{}, nil
}

func JoinPath(base, path string) string {
	return strings.TrimRight(base, "/") + "/" + path
}

func withoutUserinfo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "the endpoint in the environment"
	}
	u.User = nil
	return u.String()
}
