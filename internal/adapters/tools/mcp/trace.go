package mcp

import (
	"context"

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
