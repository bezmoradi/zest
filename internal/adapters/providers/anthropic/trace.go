package anthropic

import (
	"encoding/json/jsontext"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (a *Adapter) trace(scope domain.TraceScope, kind string, fields ...any) {
	if a.tracer == nil {
		return
	}
	a.tracer.Trace(kind, append(scope.Fields(), fields...)...)
}

func (a *Adapter) traceRequest(scope domain.TraceScope, attempt int, body []byte) {
	if a.tracer == nil {
		return
	}
	a.trace(scope, "request", "attempt", attempt, "body", jsontext.Value(a.hideKeys(string(body))))
}
