package services

import (
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (rn *run) scope() conversation.TraceScope {
	return conversation.TraceScope{RunID: rn.id, ParentCallID: rn.cfg.ParentCallID}
}

func (rn *run) trace(kind string, fields ...any) {
	if rn.deps.Tracer == nil {
		return
	}
	rn.deps.Tracer.Trace(kind, append(rn.scope().Fields(), fields...)...)
}

func since(start time.Time) int64 {
	return time.Since(start).Milliseconds()
}
