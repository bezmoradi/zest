package otel

import (
	"context"
	"maps"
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
	outcomeUnknown    = "outcome_unknown"
	errorExited       = "zest_exited"
	endReasonFinished = "finished"
	unfinishedNote    = "Zest exited before this finished"

	millisecondsPerSecond = 1000

	keyRunID          = attribute.Key("zest.run.id")
	keyParentRunID    = attribute.Key("zest.run.parent_id")
	keyParentCallID   = attribute.Key("zest.run.parent_call_id")
	keyRunEndReason   = attribute.Key("zest.run.end_reason")
	keyRunExitCode    = attribute.Key("zest.run.exit_code")
	keyPurpose        = attribute.Key("zest.request.purpose")
	keyCostUSD        = attribute.Key("zest.request.cost_usd")
	keyCostUnknown    = attribute.Key("zest.request.cost_unknown")
	keyPriceAssumed   = attribute.Key("zest.request.price_assumed")
	keyEstimated      = attribute.Key("zest.request.usage_estimated")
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
	if t, ok := e.tools[callKey{run: f.text("parent_run_id"), call: f.text("parent_call_id")}]; ok {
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
	attrs := []attribute.KeyValue{
		semconv.GenAIOperationNameInvokeAgent,
		semconv.GenAIAgentName(agentName),
		semconv.GenAIAgentVersion(e.settings.ServiceVersion),
		semconv.GenAIProviderNameKey.String(providerName(f)),
		semconv.GenAIRequestModel(f.text("model")),
		semconv.GenAIConversationID(f.text("session_id")),
		keyRunID.String(f.text("run_id")),
	}
	if parent := f.text("parent_run_id"); parent != "" {
		attrs = append(attrs, keyParentRunID.String(parent), keyParentCallID.String(f.text("parent_call_id")))
	}
	_, span := e.tracer.Start(ctx, "invoke_agent "+agentName, link, trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(attrs...))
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
	maps.DeleteFunc(e.approvals, func(key callKey, _ string) bool { return key.run == id })
	reason := f.text("reason")
	span.SetAttributes(append(r.usage.attributes(), keyRunEndReason.String(reason), keyRunExitCode.Int64(f.number("exit_code")))...)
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
	if responseModel != "" {
		attrs = append(attrs, semconv.GenAIResponseModel(responseModel))
		metricAttrs = append(metricAttrs, semconv.GenAIResponseModel(responseModel))
	}
	if _, counted := f["input_tokens"]; counted {
		usage := usageOf(f)
		if known {
			run.usage.add(usage)
		}
		attrs = append(append(attrs, usage.attributes()...), costAttributes(f)...)
		if reasoning := f.number("reasoning_tokens"); reasoning > 0 {
			attrs = append(attrs, semconv.GenAIUsageReasoningOutputTokens(int(reasoning)))
		}
		e.countUsage(f, usage, metricAttrs)
	}
	if errorKind == "" {
		firstChunk := float64(f.number("first_chunk_ms")) / millisecondsPerSecond
		attrs = append(attrs, semconv.GenAIResponseFinishReasons(f.text("stop")), semconv.GenAIResponseTimeToFirstChunk(firstChunk))
		if id := f.text("response_id"); id != "" {
			attrs = append(attrs, semconv.GenAIResponseID(id))
		}
		e.inst.firstChunk.Record(context.Background(), firstChunk, genaiconv.OperationNameChat, genaiconv.ProviderNameAttr(provider), metricAttrs...)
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

func costAttributes(f fields) []attribute.KeyValue {
	attrs := []attribute.KeyValue{keyCostUnknown.Bool(true)}
	if !f.flag("cost_unknown") {
		attrs = []attribute.KeyValue{keyCostUSD.Float64(f.costUSD())}
	}
	if f.flag("price_assumed") {
		attrs = append(attrs, keyPriceAssumed.Bool(true))
	}
	if f.flag("estimated") {
		attrs = append(attrs, keyEstimated.Bool(true))
	}
	return attrs
}

func (e *Exporter) countUsage(f fields, usage runUsage, metricAttrs []attribute.KeyValue) {
	ctx, provider := context.Background(), providerName(f)
	op, prov := genaiconv.OperationNameChat, genaiconv.ProviderNameAttr(provider)
	e.inst.tokens.Record(ctx, usage.input, op, prov, genaiconv.TokenTypeInput, metricAttrs...)
	e.inst.tokens.Record(ctx, usage.output, op, prov, genaiconv.TokenTypeOutput, metricAttrs...)
	if f.flag("cost_unknown") {
		return
	}
	attrs := []attribute.KeyValue{semconv.GenAIProviderNameKey.String(provider), semconv.GenAIRequestModel(f.text("model"))}
	if f.flag("price_assumed") {
		attrs = append(attrs, keyPriceAssumed.Bool(true))
	}
	e.inst.cost.Add(ctx, f.costUSD(), metric.WithAttributes(attrs...))
}

func (f fields) call() callKey {
	return callKey{run: f.text("run_id"), call: f.text("call_id")}
}

func (f fields) costUSD() float64 {
	return float64(f.number("cost_micro_usd")) / microUSDPerUSD
}

func (e *Exporter) approval(f fields, now time.Time) {
	source := f.text("source")
	if !f.flag("denied") {
		e.approvals[f.call()] = source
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
	e.tools[f.call()] = e.startTool(f)
}

func (e *Exporter) startTool(f fields) toolSpan {
	call, tool := f.call(), f.text("tool")
	source := e.approvals[call]
	delete(e.approvals, call)
	_, span := e.tracer.Start(e.parent(f), "execute_tool "+tool,
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(append(e.toolAttributes(f), keyApprovalSource.String(source))...))
	return toolSpan{span: span, tool: tool, source: source}
}

func (e *Exporter) toolEnd(f fields) {
	call := f.call()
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
	t, ok := e.tools[f.call()]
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
	for _, t := range req.ToolsNow() {
		r.tools[t.Name] = validText(t.Description)
	}
}

func unfinished(span trace.Span, attrs ...attribute.KeyValue) {
	span.SetAttributes(attrs...)
	span.SetStatus(codes.Error, unfinishedNote)
	span.End()
}

func usageOf(f fields) runUsage {
	cacheRead, cacheWrite := f.number("cache_read_tokens"), f.number("cache_write_tokens")
	return runUsage{input: f.number("input_tokens") + cacheRead + cacheWrite, output: f.number("output_tokens"), cacheRead: cacheRead, cacheWrite: cacheWrite}
}

func (u *runUsage) add(o runUsage) {
	u.input += o.input
	u.output += o.output
	u.cacheRead += o.cacheRead
	u.cacheWrite += o.cacheWrite
}

func (u runUsage) attributes() []attribute.KeyValue {
	return []attribute.KeyValue{
		semconv.GenAIUsageInputTokens(int(u.input)),
		semconv.GenAIUsageOutputTokens(int(u.output)),
		semconv.GenAIUsageCacheReadInputTokens(int(u.cacheRead)),
		semconv.GenAIUsageCacheCreationInputTokens(int(u.cacheWrite)),
	}
}
