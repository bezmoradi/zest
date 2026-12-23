package mcp

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	tooLongLine    = "exceeded the configured maximum line length"
	writeGrace     = 200 * time.Millisecond
	straysOnStdout = "it printed something that isn't an MCP message on its standard output, which carries only those; its own lines belong on its standard error"
)

var errUnread = errors.New("the server stopped reading what Zest sends it")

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
	unread atomic.Bool
	status atomic.Int64
	proxy  atomic.Pointer[string]
}

type proxyProblem interface {
	error
	ProxyProblem() string
}

func (d *delivery) noteProxy(err error) {
	if failed, ok := errors.AsType[proxyProblem](err); ok {
		problem := failed.ProxyProblem()
		d.proxy.Store(&problem)
	}
}

func (d *delivery) atProxy() string {
	if problem := d.proxy.Load(); problem != nil {
		return ": " + *problem
	}
	return ""
}

func withDelivery(ctx context.Context) (context.Context, *delivery) {
	d := &delivery{}
	return context.WithValue(ctx, deliveryKey{}, d), d
}

func deliveryOf(ctx context.Context) *delivery {
	if d, ok := ctx.Value(deliveryKey{}).(*delivery); ok {
		return d
	}
	return &delivery{}
}

func (d *delivery) following(req *http.Request) *http.Request {
	return req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { d.sent.Store(true) },
	}))
}

func (d *delivery) refused() bool {
	status := d.status.Load()
	return status >= http.StatusBadRequest && status < http.StatusInternalServerError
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
	stray  *straySink
	group  *group
	unread atomic.Bool
}

func (c *watchedConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	if c.unread.Load() {
		return errUnread
	}
	written := make(chan error, 1)
	go func() { written <- c.Connection.Write(ctx, msg) }()
	err, finished := awaitWrite(ctx, written)
	if !finished {
		err = errUnread
		if !c.unread.Swap(true) {
			c.group.abandon()
		}
	}
	if call, ok := msg.(*jsonrpc.Request); ok && call.IsCall() {
		d := deliveryOf(ctx)
		d.sent.Store(err == nil)
		d.unread.Store(!finished)
	}
	return err
}

func awaitWrite(ctx context.Context, written <-chan error) (error, bool) {
	select {
	case err := <-written:
		return err, true
	case <-ctx.Done():
	}
	select {
	case err := <-written:
		return err, true
	case <-time.After(writeGrace):
		return nil, false
	}
}

func (c *watchedConn) Close() error { return c.group.close() }

func (c *watchedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	if err != nil {
		c.stray.note(err)
	}
	return msg, err
}
