package mcp

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	tooLongLine    = "exceeded the configured maximum line length"
	straysOnStdout = "it printed something that isn't an MCP message on its standard output, which carries only those; its own lines belong on its standard error"
)

type straySink struct {
	mu   sync.Mutex
	seen bool
}

func (s *straySink) note(err error) {
	if connectionEnded(err) || strings.Contains(err.Error(), tooLongLine) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = true
}

func connectionEnded(err error) bool {
	for _, end := range []error{io.EOF, io.ErrUnexpectedEOF, io.ErrClosedPipe, fs.ErrClosed, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, end) {
			return true
		}
	}
	_, failedRead := errors.AsType[*fs.PathError](err)
	return failedRead
}

func (s *straySink) printed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen
}

type deliveryKey struct{}

type delivery struct {
	sent   atomic.Bool
	failed atomic.Bool
}

func withDelivery(ctx context.Context) (context.Context, *delivery) {
	d := &delivery{}
	return context.WithValue(ctx, deliveryKey{}, d), d
}

func (d *delivery) refused(err error) bool {
	return d.failed.Load() || errors.Is(err, sdk.ErrConnectionClosed) && !d.sent.Load()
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

func (c *watchedConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	err := c.Connection.Write(ctx, msg)
	call, isRequest := msg.(*jsonrpc.Request)
	if d, ok := ctx.Value(deliveryKey{}).(*delivery); ok && isRequest && call.IsCall() {
		d.sent.Store(err == nil)
		d.failed.Store(err != nil)
	}
	return err
}

func (c *watchedConn) Close() error { return c.group.close() }

func (c *watchedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	if err != nil {
		c.stray.note(err)
	}
	return msg, err
}
