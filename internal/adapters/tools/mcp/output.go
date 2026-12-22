package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	trailingData   = "invalid trailing data"
	straysOnStdout = "it printed something that isn't an MCP message on its standard output, which carries only those; its own lines belong on its standard error"
)

type straySink struct {
	mu   sync.Mutex
	seen bool
}

func (s *straySink) note(err error) {
	if _, syntax := errors.AsType[*json.SyntaxError](err); !syntax && !strings.Contains(err.Error(), trailingData) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = true
}

func (s *straySink) printed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen
}

type watchedTransport struct {
	inner   sdk.Transport
	stray   *straySink
	started func(close func() error) *group
}

func (t *watchedTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	conn, err := t.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &watchedConn{Connection: conn, stray: t.stray, group: t.started(conn.Close)}, nil
}

type watchedConn struct {
	sdk.Connection
	stray *straySink
	group *group
}

func (c *watchedConn) Close() error { return c.group.close() }

func (c *watchedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	if err != nil {
		c.stray.note(err)
	}
	return msg, err
}
