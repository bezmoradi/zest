package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"
	"time"
)

const (
	maxLineBytes       = 16 << 20
	shutdownWriteGrace = 2 * time.Second
)

type writeDeadliner interface {
	SetWriteDeadline(t time.Time) error
}

var errClosed = errors.New("the connection to the editor is closed")

type rpcError struct {
	code    int
	message string
	data    any
}

func (e *rpcError) Error() string {
	return e.message
}

func newError(code int, format string, args ...any) *rpcError {
	return &rpcError{code: code, message: fmt.Sprintf(format, args...)}
}

func invalidParams(format string, args ...any) *rpcError {
	return newError(codeInvalidParams, format, args...)
}

func sessionNotFound(id string) *rpcError {
	return &rpcError{code: codeNotFound, message: "Resource not found: session " + strconv.Quote(id) + " doesn't exist or isn't open on this connection", data: notFound{SessionID: id}}
}

type editorError struct {
	code    int
	message string
}

func (e *editorError) Error() string {
	return fmt.Sprintf("error %d: %s", e.code, e.message)
}

type reply struct {
	result jsontext.Value
	err    *wireError
}

type conn struct {
	out    io.Writer
	failed func(error)

	writeMu sync.Mutex
	broken  error

	mu       sync.Mutex
	nextID   int64
	pending  map[int64]chan reply
	closed   bool
	inflight map[string]context.CancelFunc
}

func newConn(out io.Writer, failed func(error)) *conn {
	return &conn{out: out, failed: failed, pending: map[int64]chan reply{}, inflight: map[string]context.CancelFunc{}}
}

func (c *conn) write(msg any) {
	line, err := json.Marshal(msg)
	if err != nil {
		c.failed(fmt.Errorf("encoding a message for the editor: %w", err))
		return
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.broken != nil {
		return
	}
	if _, err := c.out.Write(append(line, '\n')); err != nil {
		c.broken = err
		c.failed(fmt.Errorf("writing to the editor: %w", err))
	}
}

func (c *conn) respond(id jsontext.Value, result any) {
	if result == nil {
		result = empty{}
	}
	c.write(outResponse{JSONRPC: jsonrpcVersion, ID: id, Result: result})
}

func (c *conn) fail(id jsontext.Value, err error) {
	if id == nil {
		id = jsontext.Value("null")
	}
	var rpc *rpcError
	if !errors.As(err, &rpc) {
		rpc = newError(codeInternal, "%s", err.Error())
	}
	c.write(outResponse{JSONRPC: jsonrpcVersion, ID: id, Error: &wireError{Code: rpc.code, Message: rpc.message, Data: rpc.data}})
}

func (c *conn) notify(method string, params any) {
	c.write(outNotification{JSONRPC: jsonrpcVersion, Method: method, Params: params})
}

func (c *conn) call(ctx context.Context, method string, params any) (jsontext.Value, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errClosed
	}
	c.nextID++
	id := c.nextID
	ch := make(chan reply, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	c.write(outRequest{JSONRPC: jsonrpcVersion, ID: id, Method: method, Params: params})
	select {
	case r, ok := <-ch:
		if !ok {
			return nil, errClosed
		}
		if r.err != nil {
			return nil, &editorError{code: r.err.Code, message: r.err.Message}
		}
		return r.result, nil
	case <-ctx.Done():
		c.mu.Lock()
		_, waiting := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if waiting {
			c.notify(methodCancelRequest, outCancelRequest{RequestID: id})
		}
		return nil, ctx.Err()
	}
}

func (c *conn) answered(env envelope) {
	var id int64
	if json.Unmarshal(env.ID, &id) != nil {
		return
	}
	c.mu.Lock()
	ch, ok := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if ok {
		ch <- reply{result: env.Result, err: env.Error}
	}
}

func (c *conn) shut() {
	if out, ok := c.out.(writeDeadliner); ok {
		if err := out.SetWriteDeadline(time.Now().Add(shutdownWriteGrace)); err != nil && !errors.Is(err, os.ErrNoDeadline) {
			c.failed(fmt.Errorf("bounding the last writes to the editor: %w", err))
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	for _, cancel := range c.inflight {
		cancel()
	}
}

func (c *conn) track(id jsontext.Value, cancel context.CancelFunc) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, busy := c.inflight[string(id)]; busy {
		return false
	}
	c.inflight[string(id)] = cancel
	return true
}

func (c *conn) untrack(id jsontext.Value) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.inflight, string(id))
}

func (c *conn) cancelInbound(id jsontext.Value) {
	c.mu.Lock()
	cancel, ok := c.inflight[string(id)]
	c.mu.Unlock()
	if ok {
		cancel()
	}
}

type lineReader struct {
	r *bufio.Reader
}

func newLineReader(in io.Reader) *lineReader {
	return &lineReader{r: bufio.NewReaderSize(in, 64<<10)}
}

func (l *lineReader) next() ([]byte, bool, error) {
	var line []byte
	tooLong := false
	for {
		part, err := l.r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(part) > maxLineBytes {
				tooLong, line = true, nil
			} else {
				line = append(line, part...)
			}
		}
		switch {
		case err == nil:
			return bytes.TrimRight(line, "\r\n"), tooLong, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && (len(line) > 0 || tooLong):
			return bytes.TrimRight(line, "\r\n"), tooLong, nil
		default:
			return nil, false, err
		}
	}
}

func classify(line []byte) (envelope, *rpcError) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if !jsontext.Value(trimmed).IsValid() {
			return envelope{}, newError(codeParse, "Parse error: the line isn't valid JSON")
		}
		return envelope{}, newError(codeInvalidRequest, "Invalid request: ACP doesn't use JSON-RPC batches")
	}
	var env envelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		if jsontext.Value(trimmed).IsValid() {
			return envelope{}, newError(codeInvalidRequest, "Invalid request: the message isn't a JSON-RPC object")
		}
		return envelope{}, newError(codeParse, "Parse error: the line isn't valid JSON")
	}
	if env.JSONRPC != jsonrpcVersion {
		return env, newError(codeInvalidRequest, `Invalid request: "jsonrpc" must be "2.0"`)
	}
	if env.ID != nil && !validID(env.ID) {
		env.ID = nil
		return env, newError(codeInvalidRequest, "Invalid request: an ID must be a string or an integer")
	}
	return env, nil
}

func validID(id jsontext.Value) bool {
	switch id.Kind() {
	case '"':
		return true
	case '0':
		var n int64
		return json.Unmarshal(id, &n) == nil
	}
	return false
}

func duplicateID(id jsontext.Value) *rpcError {
	return newError(codeInvalidRequest, "Invalid request: request ID %s is already in use by a request still in progress", string(id))
}
