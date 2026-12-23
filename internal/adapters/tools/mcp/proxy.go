package mcp

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
)

type proxyProblem interface {
	error
	ProxyProblem() string
}

type proxyNote struct {
	problem atomic.Pointer[string]
}

func (n *proxyNote) begin(ctx context.Context) {
	if ctx.Err() == nil {
		n.problem.Store(nil)
	}
}

func (n *proxyNote) take(err error) {
	if failed, ok := errors.AsType[proxyProblem](err); ok {
		problem := failed.ProxyProblem()
		n.problem.Store(&problem)
	}
}

func (n *proxyNote) clause() string {
	if problem := n.problem.Load(); problem != nil {
		return ": " + *problem
	}
	return ""
}

type proxyWatch struct {
	base http.RoundTripper
	note func(ctx context.Context) *proxyNote
}

func (t proxyWatch) RoundTrip(req *http.Request) (*http.Response, error) {
	note := t.note(req.Context())
	note.begin(req.Context())
	resp, err := t.base.RoundTrip(req)
	note.take(err)
	return resp, err
}
