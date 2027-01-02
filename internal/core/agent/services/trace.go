package services

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const modelCallKind = "model_call"

func (rn *run) scope() conversation.TraceScope {
	return rn.scopeUnder(rn.cfg.ParentCallID)
}

func (rn *run) scopeUnder(parentCall string) conversation.TraceScope {
	return conversation.TraceScope{SessionID: rn.cfg.SessionID, RunID: rn.id, ParentCallID: domain.HideKeysInProse(parentCall, rn.cfg.HiddenKeys())}
}

func (rn *run) trace(kind string, fields ...any) {
	if rn.deps.Tracer == nil {
		return
	}
	rn.traceIn(rn.scope(), kind, fields)
}

func (rn *run) traceIn(scope conversation.TraceScope, kind string, fields []any) {
	rn.deps.Tracer.Trace(kind, append(scope.Fields(), rn.withoutKeys(fields)...)...)
}

func (rn *run) withoutKeys(fields []any) []any {
	keys, hidden := rn.cfg.HiddenKeys(), slices.Clone(fields)
	for i, value := range hidden {
		if text, ok := value.(string); ok {
			hidden[i] = domain.HideKeysInProse(text, keys)
		}
	}
	return hidden
}

func (rn *run) traceStart() {
	fields := []any{"session_id", rn.cfg.SessionID, "provider", rn.deps.Provider.Name(), "model", rn.cfg.Model}
	if rn.cfg.ParentRunID != "" {
		fields = append(fields, "parent_run_id", rn.cfg.ParentRunID)
	}
	rn.trace("run_start", fields...)
}

func (rn *run) callModel(purpose string, req conversation.Request, call func() (conversation.Response, error)) (conversation.Response, error) {
	started := time.Now()
	resp, err := call()
	resp.Stop = domain.HideKeysInStop(resp.Stop, rn.cfg.HiddenKeys())
	perr, refused := errors.AsType[*conversation.ProviderError](err)
	if refused && (purpose == doorModelPurpose || !rn.canDropThinking(perr)) {
		if unsaved := rn.recordFailedRequest(perr); unsaved != nil {
			err = fmt.Errorf("%w; %w", err, unsaved)
		}
	}
	if rn.deps.Tracer == nil {
		return resp, err
	}
	server := rn.deps.Provider.Server()
	fields := []any{"purpose", purpose, "provider", rn.deps.Provider.Name(), "server_address", server.Address, "server_port", server.Port, "model", req.Model}
	if limit := rn.deps.Provider.OutputLimit(req.Model, req.MaxOutputTokens); limit > 0 {
		fields = append(fields, "max_output_tokens", limit)
	}
	fields = append(fields, "duration_ms", since(started), "input", contracts.Content(func() any { return domain.HideKeysInRequest(req, rn.cfg.HiddenKeys()) }))
	if err != nil {
		kind := "error"
		if refused {
			kind = perr.Kind.String()
			if perr.Usage != (conversation.Usage{}) {
				fields = append(fields, usageFields(perr.Usage)...)
			}
		}
		rn.traceIn(req.Trace, modelCallKind, append(fields, "error_kind", kind, "error", err.Error()))
		return resp, err
	}
	fields = append(fields,
		"response_model", resp.Model,
		"response_id", resp.ID,
		"request_id", resp.RequestID,
		"first_chunk_ms", resp.FirstChunk.Milliseconds(),
		"stop", resp.Stop.Raw,
		"output", contracts.Content(func() any { return domain.HideKeysInReply(resp, rn.cfg.HiddenKeys()).Message }),
	)
	rn.traceIn(req.Trace, modelCallKind, append(fields, usageFields(resp.Usage)...))
	return resp, err
}

func usageFields(u conversation.Usage) []any {
	fields := []any{
		"input_tokens", u.InputTokens,
		"output_tokens", u.OutputTokens,
		"reasoning_tokens", u.ReasoningTokens,
		"cache_read_tokens", u.CacheReadTokens,
		"cache_write_tokens", u.CacheWrite5mTokens + u.CacheWrite1hTokens,
	}
	if u.CostUnknown {
		fields = append(fields, "cost_unknown", true)
	} else {
		fields = append(fields, "cost_micro_usd", u.CostMicroUSD)
	}
	if u.PriceAssumed {
		fields = append(fields, "price_assumed", true)
	}
	if u.Estimated {
		fields = append(fields, "estimated", true)
	}
	return fields
}

func (rn *run) tracedArguments(call conversation.ToolCall) contracts.Content {
	return func() any { return domain.HideKeysInAPIText(string(call.Input), rn.cfg.HiddenKeys()) }
}

func since(start time.Time) int64 {
	return time.Since(start).Milliseconds()
}
