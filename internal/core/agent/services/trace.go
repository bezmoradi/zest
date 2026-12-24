package services

import (
	"errors"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const modelCallKind = "model_call"

func (rn *run) scope() conversation.TraceScope {
	return conversation.TraceScope{SessionID: rn.cfg.SessionID, RunID: rn.id, ParentCallID: rn.cfg.ParentCallID}
}

func (rn *run) trace(kind string, fields ...any) {
	if rn.deps.Tracer == nil {
		return
	}
	rn.deps.Tracer.Trace(kind, append(rn.scope().Fields(), fields...)...)
}

func (rn *run) callModel(purpose string, req conversation.Request, call func() (conversation.Response, error)) (conversation.Response, error) {
	started := time.Now()
	resp, err := call()
	resp.Stop = domain.HideKeysInStop(resp.Stop, rn.cfg.HiddenKeys())
	if rn.deps.Tracer == nil {
		return resp, err
	}
	server := rn.deps.Provider.Server()
	fields := []any{"purpose", purpose, "provider", rn.deps.Provider.Name(), "server_address", server.Address, "server_port", server.Port, "model", req.Model, "max_output_tokens", req.MaxOutputTokens, "duration_ms", since(started), "input", contracts.Content(func() any { return domain.HideKeysInRequest(req, rn.cfg.HiddenKeys()) })}
	if err != nil {
		kind := "error"
		if perr, ok := errors.AsType[*conversation.ProviderError](err); ok {
			kind = perr.Kind.String()
		}
		rn.deps.Tracer.Trace(modelCallKind, append(append(req.Trace.Fields(), fields...), "error_kind", kind, "error", domain.HideKeysInProse(err.Error(), rn.cfg.HiddenKeys()))...)
		return resp, err
	}
	u := resp.Usage
	rn.deps.Tracer.Trace(modelCallKind, append(append(req.Trace.Fields(), fields...),
		"response_model", resp.Model,
		"response_id", resp.ID,
		"request_id", resp.RequestID,
		"first_chunk_ms", resp.FirstChunk.Milliseconds(),
		"stop", resp.Stop.Raw,
		"input_tokens", u.InputTokens+u.CompactionInputTokens,
		"output_tokens", u.OutputTokens+u.CompactionOutputTokens,
		"reasoning_tokens", u.ReasoningTokens,
		"cache_read_tokens", u.CacheReadTokens+u.CompactionCacheReadTokens,
		"cache_write_tokens", u.CacheWrite5mTokens+u.CacheWrite1hTokens+u.CompactionCacheWriteTokens,
		"cost_micro_usd", u.CostMicroUSD,
		"output", contracts.Content(func() any { return domain.HideKeysInReply(resp, rn.cfg.HiddenKeys()).Message }),
	)...)
	return resp, err
}

func (rn *run) tracedArguments(call conversation.ToolCall) contracts.Content {
	return func() any { return domain.HideKeysInAPIText(string(call.Input), rn.cfg.HiddenKeys()) }
}

func since(start time.Time) int64 {
	return time.Since(start).Milliseconds()
}
