package otel

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"
)

const (
	extensionSpanPrefix = "zest.extension"
	doorNetFamily       = "net"
	doorHTTP            = "http"
	doorExec            = "exec"
	doorModel           = "model"
	purposeExtension    = "extension"
	runPassed           = "passed"

	keyExtensionKind   = attribute.Key("zest.extension.kind")
	keyExtensionStatus = attribute.Key("zest.extension.status")
	keyDoor            = attribute.Key("zest.extension.door")
	keyDoorOp          = attribute.Key("zest.extension.op")
	keyDoorGrant       = attribute.Key("zest.extension.grant")
	keyNetBytesSent    = attribute.Key("zest.extension.net.bytes_sent")
	keyNetBytesRecv    = attribute.Key("zest.extension.net.bytes_received")
	keyDoorPaths       = attribute.Key("zest.extension.paths")
)

type doorEvent struct {
	f   fields
	end time.Time
}

type extensionRunKey struct {
	call, extension, kind string
}

func (f fields) texts(key string) []string {
	list, ok := f[key].([]string)
	if !ok {
		return nil
	}
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = validText(s)
	}
	return out
}

func runKey(f fields) extensionRunKey {
	return extensionRunKey{call: f.text("call_id"), extension: f.text("extension"), kind: f.text("kind")}
}

func (e *Exporter) doorUse(f fields, now time.Time) {
	run := f.text("run_id")
	if e.doors[run] == nil {
		e.doors[run] = map[extensionRunKey][]doorEvent{}
	}
	k := runKey(f)
	e.doors[run][k] = append(e.doors[run][k], doorEvent{f: f, end: now})
}

func (e *Exporter) endTool(f fields, span trace.Span) {
	run := f.text("run_id")
	if e.endedTools[run] == nil {
		e.endedTools[run] = map[string]trace.SpanContext{}
	}
	e.endedTools[run][f.text("call_id")] = span.SpanContext()
}

func (e *Exporter) extensionChat(f fields, span trace.Span) {
	if f.text("purpose") != purposeExtension {
		return
	}
	run := f.text("run_id")
	e.extensionChats[run] = append(e.extensionChats[run], span.SpanContext())
}

func (e *Exporter) extensionRun(f fields, now time.Time) {
	run, k := f.text("run_id"), runKey(f)
	events := e.doors[run][k]
	delete(e.doors[run], k)
	parent := e.parent(f)
	if t, ok := e.tools[callKey{run: run, call: k.call}]; ok {
		parent = trace.ContextWithSpan(context.Background(), t.span)
	} else if ended, ok := e.endedTools[run][k.call]; ok {
		parent = trace.ContextWithSpanContext(context.Background(), ended)
	}
	status := f.text("status")
	started := now.Add(-time.Duration(f.number("duration_ms")) * time.Millisecond)
	ctx, span := e.tracer.Start(parent, extensionSpanPrefix+" "+k.extension,
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithTimestamp(started),
		trace.WithAttributes(keyExtensionKind.String(k.kind), keyExtensionStatus.String(status)))
	if status != runPassed {
		reason := f.text("reason")
		span.SetAttributes(semconv.ErrorTypeKey.String(reason))
		span.SetStatus(codes.Error, reason)
	}
	for _, ev := range events {
		e.doorSpan(ctx, run, ev)
	}
	span.End(trace.WithTimestamp(now))
}

func (e *Exporter) doorSpan(ctx context.Context, run string, ev doorEvent) {
	f := ev.f
	door := f.text("door")
	family := door
	if strings.HasPrefix(door, doorNetFamily+".") {
		family = doorNetFamily
	}
	attrs := []attribute.KeyValue{keyDoor.String(door)}
	if op := f.text("op"); op != "" {
		attrs = append(attrs, keyDoorOp.String(op))
	}
	if grant := f.text("grant"); grant != "" {
		attrs = append(attrs, keyDoorGrant.String(grant))
	}
	switch f.text("transport") {
	case semconv.NetworkTransportTCP.Value.AsString():
		attrs = append(attrs, semconv.NetworkTransportTCP)
	case semconv.NetworkTransportUDP.Value.AsString():
		attrs = append(attrs, semconv.NetworkTransportUDP)
	}
	sent, received := int(f.number("sent_bytes")), int(f.number("received_bytes"))
	var links []trace.Link
	switch family {
	case doorNetFamily:
		attrs = append(attrs, keyNetBytesSent.Int(sent), keyNetBytesRecv.Int(received))
	case doorHTTP:
		attrs = append(attrs, semconv.HTTPRequestBodySize(sent), semconv.HTTPResponseBodySize(received))
		if status := f.number("status"); status > 0 {
			attrs = append(attrs, semconv.HTTPResponseStatusCode(int(status)))
		}
	case doorExec:
		if _, ran := f["exit_code"]; ran {
			attrs = append(attrs, semconv.ProcessExitCode(int(f.number("exit_code"))))
		}
	case doorModel:
		attrs = append(attrs, semconv.GenAIUsageInputTokens(int(f.number("input_tokens"))), semconv.GenAIUsageOutputTokens(int(f.number("output_tokens"))))
		if chats := e.extensionChats[run]; len(chats) > 0 {
			links = append(links, trace.Link{SpanContext: chats[0]})
			e.extensionChats[run] = chats[1:]
		}
	}
	if e.settings.IncludeContent {
		attrs = append(attrs, doorContent(f)...)
	}
	started := ev.end.Add(-time.Duration(f.number("duration_ms")) * time.Millisecond)
	_, span := e.tracer.Start(ctx, extensionSpanPrefix+"."+family,
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithTimestamp(started),
		trace.WithLinks(links...),
		trace.WithAttributes(attrs...))
	if code := f.text("error"); code != "" {
		span.SetAttributes(semconv.ErrorTypeKey.String(code))
		span.SetStatus(codes.Error, code)
	}
	span.End(trace.WithTimestamp(ev.end))
}

func doorContent(f fields) []attribute.KeyValue {
	var attrs []attribute.KeyValue
	if u := f.text("url"); u != "" {
		attrs = append(attrs, semconv.URLFull(u))
	}
	if host := f.text("host"); host != "" {
		attrs = append(attrs, semconv.ServerAddress(host))
		if port := f.number("port"); port > 0 {
			attrs = append(attrs, semconv.ServerPort(int(port)))
		}
	}
	if host, port, ok := splitAddress(f.text("local")); ok {
		attrs = append(attrs, semconv.NetworkLocalAddress(host), semconv.NetworkLocalPort(port))
	}
	if host, port, ok := splitAddress(f.text("remote")); ok {
		attrs = append(attrs, semconv.NetworkPeerAddress(host), semconv.NetworkPeerPort(port))
	}
	if v := f.text("tls_version"); v != "" {
		attrs = append(attrs, semconv.TLSProtocolVersion(v))
	}
	if argv := f.texts("argv"); len(argv) > 0 {
		attrs = append(attrs, semconv.ProcessCommandArgs(argv...))
	}
	if paths := f.texts("paths"); len(paths) > 0 {
		attrs = append(attrs, keyDoorPaths.StringSlice(paths))
	}
	return attrs
}

func splitAddress(address string) (string, int, bool) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return "", 0, false
	}
	return host, n, true
}
