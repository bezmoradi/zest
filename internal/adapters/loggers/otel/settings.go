package otel

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	envSDKDisabled      = "OTEL_SDK_DISABLED"
	envEndpoint         = "OTEL_EXPORTER_OTLP_ENDPOINT"
	envTracesEndpoint   = "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
	envMetricsEndpoint  = "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"
	envHeaders          = "OTEL_EXPORTER_OTLP_HEADERS"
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

var HeaderVariables = []string{
	envHeaders,
	"OTEL_EXPORTER_OTLP_TRACES_HEADERS",
	"OTEL_EXPORTER_OTLP_METRICS_HEADERS",
	"OTEL_EXPORTER_OTLP_LOGS_HEADERS",
}

type SettingError string

func (e SettingError) Error() string { return string(e) }

type Settings struct {
	Endpoint       string
	Headers        map[string]string
	IncludeContent bool
	ServiceVersion string
	Getenv         func(string) string
	OnFailure      func(err error, first bool)
	Proxy          func(*http.Request) (*url.URL, error)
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
	for _, name := range []string{envEndpoint, envTracesEndpoint, envMetricsEndpoint} {
		if err := checkEndpointVariable(name, getenv(name)); err != nil {
			return plan{}, err
		}
	}
	if strings.EqualFold(strings.TrimSpace(getenv(envSDKDisabled)), "true") {
		return plan{}, nil
	}
	for _, name := range []string{envProtocol, envTracesProtocol, envMetricsProtocol} {
		if v := strings.TrimSpace(getenv(name)); v != "" && v != protocolHTTP {
			return plan{}, SettingError(fmt.Sprintf("%s is %q; Zest sends telemetry only as OTLP over HTTP with protobuf, %q", name, v, protocolHTTP))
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
		return signal{}, SettingError(fmt.Sprintf("%s is %q; Zest exports only %q or %q", exporterVar, v, exporterOTLP, exporterNone))
	}
	if s.Endpoint != "" {
		url := JoinPath(s.Endpoint, path)
		return signal{on: true, url: url, shownURL: url}, nil
	}
	if v := strings.TrimSpace(getenv(endpointVar)); v != "" {
		return signal{on: true, shownURL: conversation.ShownURL(v)}, nil
	}
	if v := strings.TrimSpace(getenv(envEndpoint)); v != "" {
		base, _, _ := strings.Cut(v, "?")
		return signal{on: true, shownURL: conversation.ShownURL(JoinPath(base, path))}, nil
	}
	return signal{}, nil
}

func JoinPath(base, path string) string {
	return strings.TrimRight(base, "/") + "/" + path
}

func checkEndpointVariable(name, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	switch {
	case err == nil && u.User != nil:
		return SettingError(fmt.Sprintf("%s must not hold a user name or password: put credentials in %s", name, envHeaders))
	case err != nil && strings.Contains(raw, "@"):
		return SettingError(fmt.Sprintf("%s isn't an http or https URL Zest can read; its value isn't shown, since it may hold a password", name))
	case err != nil && strings.Contains(raw, "://"):
		return SettingError(fmt.Sprintf("%s is %q, which %s", name, conversation.ShownURL(raw), conversation.UnreadableURL(raw)))
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return SettingError(fmt.Sprintf("%s is %q; it must be an http or https URL with a host, such as \"https://collector.example.com:4318\"", name, conversation.ShownURL(raw)))
	}
	return nil
}
