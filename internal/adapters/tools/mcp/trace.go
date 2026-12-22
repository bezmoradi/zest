package mcp

import (
	"bytes"
	"context"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

type tracedTransport struct {
	inner   sdk.Transport
	server  string
	private *private
	tracer  contracts.Tracer
}

func (t *tracedTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	conn, err := t.inner.Connect(ctx)
	if err != nil {
		t.tracer.Trace("mcp_error", "server", t.server, "error", "connecting: "+tracedError{err: err, private: t.private}.Error())
		return nil, err
	}
	return &tracedConn{inner: conn, server: t.server, private: t.private, tracer: t.tracer}, nil
}

type tracedConn struct {
	inner   sdk.Connection
	server  string
	private *private
	tracer  contracts.Tracer
}

func (c *tracedConn) SessionID() string { return c.inner.SessionID() }

func (c *tracedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.inner.Read(ctx)
	c.note("receive", msg, err)
	return msg, err
}

func (c *tracedConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	err := c.inner.Write(ctx, msg)
	c.note("send", msg, err)
	return err
}

func (c *tracedConn) Close() error { return c.inner.Close() }

func (c *tracedConn) note(direction string, msg jsonrpc.Message, err error) {
	if err != nil {
		c.tracer.Trace("mcp_error", "server", c.server, "direction", direction, "error", tracedError{err: err, private: c.private}.Error())
		return
	}
	data, encErr := jsonrpc.EncodeMessage(msg)
	if encErr != nil {
		c.tracer.Trace("mcp_error", "server", c.server, "direction", direction, "error", "encoding the message for the trace: "+encErr.Error())
		return
	}
	shown, hideErr := c.private.hideInMessage(data)
	if hideErr != nil {
		c.tracer.Trace("mcp_error", "server", c.server, "direction", direction, "error", "hiding what Zest sends the server in the message for the trace: "+c.private.hideAll(hideErr.Error()))
		return
	}
	c.tracer.Trace("mcp", "server", c.server, "direction", direction, "message", shown)
}

const (
	maxTracedStderrBytes = 1 << 20
	stderrCapNote        = "[Zest traces no more of this server's standard error: it wrote more than 1 MiB]"
)

type stderrLines struct {
	mu      sync.Mutex
	server  string
	tracer  contracts.Tracer
	partial []byte
	traced  int
	capped  bool
}

func (s *stderrLines) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.capped {
		return len(p), nil
	}
	s.partial = append(s.partial, p...)
	for !s.capped {
		i := bytes.IndexByte(s.partial, '\n')
		if i < 0 {
			break
		}
		s.line(s.partial[:i])
		s.partial = s.partial[i+1:]
	}
	if s.capped || len(s.partial) > stderrTailBytes {
		s.line(s.partial)
		s.partial = nil
	}
	return len(p), nil
}

func (s *stderrLines) line(text []byte) {
	if s.capped {
		return
	}
	if s.traced += len(text) + 1; s.traced > maxTracedStderrBytes {
		s.capped = true
		s.tracer.Trace("mcp_stderr", "server", s.server, "line", stderrCapNote)
		return
	}
	s.tracer.Trace("mcp_stderr", "server", s.server, "line", string(text))
}
