package otel

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/semconv/v1.41.0/genaiconv"
	"go.opentelemetry.io/otel/trace"

	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	agentName         = "zest"
	sessionSpanName   = "zest session"
	toolTypeFunction  = "function"
	statusCompleted   = "completed"
	outcomeDenied     = "denied"
	endReasonFinished = "finished"
	unfinishedNote    = "Zest exited before this finished"

	millisecondsPerSecond = 1000

	keyRunID          = attribute.Key("zest.run.id")
	keyRunEndReason   = attribute.Key("zest.run.end_reason")
	keyRunExitCode    = attribute.Key("zest.run.exit_code")
	keyPurpose        = attribute.Key("zest.request.purpose")
	keyCostUSD        = attribute.Key("zest.request.cost_usd")
	keyApprovalSource = attribute.Key("zest.approval.source")
	keyToolOutcome    = attribute.Key("zest.tool.outcome")
	keyBuildTasks     = attribute.Key("zest.build.tasks")
	keyBuildReport    = attribute.Key("zest.build.report")
)

type fields map[string]any

func fieldsOf(list []any) fields {
	f := make(fields, len(list)/2)
	for i := 0; i+1 < len(list); i += 2 {
		if k, ok := list[i].(string); ok {
			f[k] = list[i+1]
		}
	}
	return f
}

func (f fields) text(key string) string {
	if s, ok := f[key].(string); ok {
		return validText(s)
	}
	return ""
}

func (f fields) number(key string) int64 {
	switch v := f[key].(type) {
	case int:
		return int64(v)
	case int64:
		return v
	}
	return 0
}

func (f fields) flag(key string) bool {
	b, ok := f[key].(bool)
	return ok && b
}

func (f fields) content(key string) any {
	c, ok := f[key].(contracts.Content)
	if !ok || c == nil {
		return nil
	}
	return c()
}

func (e *Exporter) Trace(kind string, list ...any) {
	f := fieldsOf(list)
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.exiting.Load() {
		return
	}
	switch kind {
	case "run_start":
		e.runStart(f)
	case "run_end":
		e.runEnd(f)
	case "model_call":
		e.modelCall(f, now)
	case "approval":
		e.approval(f, now)
	case "tool_start":
		e.toolStart(f)
	case "tool":
		e.toolEnd(f)
	case "build_report":
		e.buildReport(f)
	case "extension_io":
		e.doorUse(f, now)
	case "extension_run":
		e.extensionRun(f, now)
	}
}

func (e *Exporter) parent(f fields) context.Context {
	if r, ok := e.runs[f.text("run_id")]; ok {
		return trace.ContextWithSpan(context.Background(), r.span)
	}
	return context.Background()
}

func (e *Exporter) runOrigin(f fields) (context.Context, trace.SpanStartOption) {
	ctx := context.Background()
	if t, ok := e.tools[f.text("parent_call_id")]; ok {
		return trace.ContextWithSpan(ctx, t.span), trace.WithLinks()
	}
	id := f.text("session_id")
	session, ok := e.sessions[id]
	if !ok {
		_, session = e.tracer.Start(ctx, sessionSpanName,
			trace.WithSpanKind(trace.SpanKindInternal),
			trace.WithAttributes(semconv.GenAIAgentName(agentName), semconv.GenAIConversationID(id)))
		e.sessions[id] = session
	}
	return ctx, trace.WithLinks(trace.Link{SpanContext: session.SpanContext()})
}

func (e *Exporter) runStart(f fields) {
	ctx, link := e.runOrigin(f)
	_, span := e.tracer.Start(ctx, "invoke_agent "+agentName,
		link,
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(
			semconv.GenAIOperationNameInvokeAgent,
			semconv.GenAIAgentName(agentName),
			semconv.GenAIAgentVersion(e.settings.ServiceVersion),
			semconv.GenAIProviderNameKey.String(providerName(f)),
			semconv.GenAIRequestModel(f.text("model")),
			semconv.GenAIConversationID(f.text("session_id")),
			keyRunID.String(f.text("run_id")),
		))
	e.runs[f.text("run_id")] = runSpan{span: span, conversation: f.text("session_id"), tools: map[string]string{}, usage: &runUsage{}}
}

func (e *Exporter) runEnd(f fields) {
	id := f.text("run_id")
	r, ok := e.runs[id]
	if !ok {
		return
	}
	span := r.span
	delete(e.runs, id)
	delete(e.doors, id)
	delete(e.extensionChats, id)
	delete(e.endedTools, id)
	for call, a := range e.approvals {
		if a.run == id {
			delete(e.approvals, call)
		}
	}
	reason := f.text("reason")
	span.SetAttributes(keyRunEndReason.String(reason), keyRunExitCode.Int64(f.number("exit_code")),
		semconv.GenAIUsageInputTokens(int(r.usage.input)),
		semconv.GenAIUsageOutputTokens(int(r.usage.output)),
		semconv.GenAIUsageCacheReadInputTokens(int(r.usage.cacheRead)),
		semconv.GenAIUsageCacheCreationInputTokens(int(r.usage.cacheWrite)),
	)
	if reason != endReasonFinished {
		span.SetAttributes(semconv.ErrorTypeKey.String(reason))
		span.SetStatus(codes.Error, reason)
	}
	span.End()
}

var conventionalProviders = map[string]attribute.KeyValue{
	"gemini": semconv.GenAIProviderNameGCPGemini,
	"grok":   semconv.GenAIProviderNameXAI,
}

func providerName(f fields) string {
	name := f.text("provider")
	if known, ok := conventionalProviders[name]; ok {
		return known.Value.AsString()
	}
	return name
}

func (e *Exporter) modelCall(f fields, now time.Time) {
	provider, model, responseModel := providerName(f), f.text("model"), f.text("response_model")
	started := now.Add(-time.Duration(f.number("duration_ms")) * time.Millisecond)
	attrs := []attribute.KeyValue{
		semconv.GenAIOperationNameChat,
		semconv.GenAIProviderNameKey.String(provider),
		semconv.GenAIRequestModel(model),
		semconv.GenAIRequestStream(true),
		keyPurpose.String(f.text("purpose")),
	}
	metricAttrs := []attribute.KeyValue{semconv.GenAIRequestModel(model)}
	if address := f.text("server_address"); address != "" {
		server := []attribute.KeyValue{semconv.ServerAddress(address), semconv.ServerPort(int(f.number("server_port")))}
		attrs = append(attrs, server...)
		metricAttrs = append(metricAttrs, server...)
	}
	if provider == semconv.GenAIProviderNameOpenAI.Value.AsString() {
		attrs = append(attrs, semconv.OpenAIAPITypeResponses)
	}
	run, known := e.runs[f.text("run_id")]
	if known && run.conversation != "" {
		attrs = append(attrs, semconv.GenAIConversationID(run.conversation))
	}
	if n := f.number("max_output_tokens"); n > 0 {
		attrs = append(attrs, semconv.GenAIRequestMaxTokens(int(n)))
	}
	errorKind := f.text("error_kind")
	if errorKind == "" {
		input := f.number("input_tokens")
		cacheRead, cacheWrite := f.number("cache_read_tokens"), f.number("cache_write_tokens")
		output := f.number("output_tokens")
		cost := float64(f.number("cost_micro_usd")) / microUSDPerUSD
		firstChunk := float64(f.number("first_chunk_ms")) / millisecondsPerSecond
		if known {
			run.usage.add(input+cacheRead+cacheWrite, output, cacheRead, cacheWrite)
		}
		attrs = append(attrs,
			semconv.GenAIUsageInputTokens(int(input+cacheRead+cacheWrite)),
			semconv.GenAIUsageOutputTokens(int(output)),
			semconv.GenAIUsageCacheReadInputTokens(int(cacheRead)),
			semconv.GenAIUsageCacheCreationInputTokens(int(cacheWrite)),
			semconv.GenAIResponseFinishReasons(f.text("stop")),
			semconv.GenAIResponseTimeToFirstChunk(firstChunk),
			keyCostUSD.Float64(cost),
		)
		if id := f.text("response_id"); id != "" {
			attrs = append(attrs, semconv.GenAIResponseID(id))
		}
		if reasoning := f.number("reasoning_tokens"); reasoning > 0 {
			attrs = append(attrs, semconv.GenAIUsageReasoningOutputTokens(int(reasoning)))
		}
		if responseModel != "" {
			attrs = append(attrs, semconv.GenAIResponseModel(responseModel))
			metricAttrs = append(metricAttrs, semconv.GenAIResponseModel(responseModel))
		}
		ctx := context.Background()
		op, prov := genaiconv.OperationNameChat, genaiconv.ProviderNameAttr(provider)
		e.inst.tokens.Record(ctx, input+cacheRead+cacheWrite, op, prov, genaiconv.TokenTypeInput, metricAttrs...)
		e.inst.tokens.Record(ctx, output, op, prov, genaiconv.TokenTypeOutput, metricAttrs...)
		e.inst.firstChunk.Record(ctx, firstChunk, op, prov, metricAttrs...)
		e.inst.cost.Add(ctx, cost, metric.WithAttributes(semconv.GenAIProviderNameKey.String(provider), semconv.GenAIRequestModel(model)))
	} else {
		attrs = append(attrs, semconv.ErrorTypeKey.String(errorKind))
		metricAttrs = append(metricAttrs, semconv.ErrorTypeKey.String(errorKind))
	}
	e.inst.duration.Record(context.Background(), now.Sub(started).Seconds(), genaiconv.OperationNameChat, genaiconv.ProviderNameAttr(provider), metricAttrs...)
	if e.settings.IncludeContent {
		input := f.content("input")
		e.learnTools(f.text("run_id"), input)
		attrs = append(attrs, requestContent(input)...)
		attrs = append(attrs, responseContent(f.content("output"), f.text("stop"))...)
	}
	_, span := e.tracer.Start(e.parent(f), "chat "+model, trace.WithSpanKind(trace.SpanKindClient), trace.WithTimestamp(started), trace.WithAttributes(attrs...))
	if errorKind != "" {
		span.SetStatus(codes.Error, errorKind)
	}
	span.End(trace.WithTimestamp(now))
	e.extensionChat(f, span)
}

func (e *Exporter) approval(f fields, now time.Time) {
	call, source := f.text("call_id"), f.text("source")
	if !f.flag("denied") {
		e.approvals[call] = approval{run: f.text("run_id"), source: source}
		return
	}
	tool := f.text("tool")
	started := now.Add(-time.Duration(f.number("waited_ms")) * time.Millisecond)
	_, span := e.tracer.Start(e.parent(f), "execute_tool "+tool,
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithTimestamp(started),
		trace.WithAttributes(append(e.toolAttributes(f), keyApprovalSource.String(source), keyToolOutcome.String(outcomeDenied))...))
	span.End(trace.WithTimestamp(now))
	e.countToolCall(tool, source, outcomeDenied)
}

func (e *Exporter) toolStart(f fields) {
	e.tools[f.text("call_id")] = e.startTool(f)
}

func (e *Exporter) startTool(f fields) toolSpan {
	call := f.text("call_id")
	a := e.approvals[call]
	delete(e.approvals, call)
	_, span := e.tracer.Start(e.parent(f), "execute_tool "+f.text("tool"),
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(append(e.toolAttributes(f), keyApprovalSource.String(a.source))...))
	return toolSpan{span: span, source: a.source}
}

func (e *Exporter) toolEnd(f fields) {
	call := f.text("call_id")
	t, ok := e.tools[call]
	if ok {
		delete(e.tools, call)
	} else {
		t = e.startTool(f)
	}
	span := t.span
	status := f.text("status")
	span.SetAttributes(keyToolOutcome.String(status))
	if status != statusCompleted {
		span.SetAttributes(semconv.ErrorTypeKey.String(status))
		span.SetStatus(codes.Error, status)
	}
	if e.settings.IncludeContent {
		span.SetAttributes(toolContent(f.content("arguments"), f.content("result"))...)
	}
	span.End()
	e.endTool(f, span)
	e.countToolCall(f.text("tool"), t.source, status)
}

func (e *Exporter) buildReport(f fields) {
	t, ok := e.tools[f.text("call_id")]
	if !ok {
		return
	}
	t.span.SetAttributes(keyBuildTasks.Int64(f.number("tasks")), keyBuildReport.String(f.text("outcome")))
}

func (e *Exporter) countToolCall(tool, source, outcome string) {
	e.inst.toolCalls.Add(context.Background(), 1, metric.WithAttributes(semconv.GenAIToolName(tool), keyApprovalSource.String(source), keyToolOutcome.String(outcome)))
}

func (e *Exporter) toolAttributes(f fields) []attribute.KeyValue {
	tool := f.text("tool")
	attrs := []attribute.KeyValue{
		semconv.GenAIOperationNameExecuteTool,
		semconv.GenAIToolName(tool),
		semconv.GenAIToolCallID(f.text("call_id")),
		semconv.GenAIToolType(toolTypeFunction),
	}
	if description, ok := e.runs[f.text("run_id")].tools[tool]; ok {
		attrs = append(attrs, semconv.GenAIToolDescription(description))
	}
	return attrs
}

func (e *Exporter) learnTools(run string, input any) {
	r, ok := e.runs[run]
	req, isRequest := input.(conversation.Request)
	if !ok || !isRequest {
		return
	}
	for _, t := range req.Tools {
		r.tools[t.Name] = validText(t.Description)
	}
}

func unfinished(span trace.Span) {
	span.SetStatus(codes.Error, unfinishedNote)
	span.End()
}

func (u *runUsage) add(input, output, cacheRead, cacheWrite int64) {
	u.input += input
	u.output += output
	u.cacheRead += cacheRead
	u.cacheWrite += cacheWrite
}
