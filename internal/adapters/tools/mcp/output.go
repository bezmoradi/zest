package mcp

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"sync"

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
	left error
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

func (s *straySink) leave(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.left = errors.Join(s.left, err)
}

func (s *straySink) leftover() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.left
}

func (s *straySink) printed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen
}

type watchedTransport struct {
	inner   sdk.Transport
	stray   *straySink
	started func()
}

func (t *watchedTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	conn, err := t.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	t.started()
	return &watchedConn{Connection: conn, stray: t.stray}, nil
}

type watchedConn struct {
	sdk.Connection
	stray *straySink
}

func (c *watchedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	if err != nil {
		c.stray.note(err)
	}
	return msg, err
}
