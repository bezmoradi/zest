package mcp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	firstListenWait   = time.Second
	longestListenWait = time.Minute
	maxEventBytes     = 1 << 20
	streamlessVersion = "2026-07-28"
	toolsChanged      = "notifications/tools/list_changed"
)

var errEventTooLarge = fmt.Errorf("the server sent an event of more than %d MiB, which Zest doesn't read", maxEventBytes>>20)

type listener struct {
	client  *http.Client
	address string
	session string
	version string
	note    func(msg jsonrpc.Message, err error)
	changed func()
}

func reportsChanges(session *sdk.ClientSession) bool {
	started := session.InitializeResult()
	return started.ProtocolVersion < streamlessVersion && started.Capabilities.Tools != nil && started.Capabilities.Tools.ListChanged
}

func (c *Client) hearChanges(server Server, client *http.Client, connected *conn, changes *toolChanges) context.CancelFunc {
	ctx, stop := context.WithCancel(context.Background())
	staying := *client
	staying.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	l := listener{
		client:  &staying,
		address: server.URL,
		session: connected.session.ID(),
		version: connected.session.InitializeResult().ProtocolVersion,
		note:    func(jsonrpc.Message, error) {},
		changed: func() { changes.changed(ctx, nil) },
	}
	if c.cfg.Tracer != nil {
		traced := &tracedConn{server: server.Name, private: connected.private, tracer: c.cfg.Tracer}
		l.note = func(msg jsonrpc.Message, err error) { traced.note("receive", msg, err) }
	}
	go l.listen(ctx)
	return stop
}

func (l listener) listen(ctx context.Context) {
	for wait := firstListenWait; l.hear(ctx) && ctx.Err() == nil; wait = min(2*wait, longestListenWait) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (l listener) hear(ctx context.Context) (again bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.address, nil)
	if err != nil {
		l.note(nil, err)
		return false
	}
	req.Header.Set("Accept", eventStream)
	req.Header.Set("Mcp-Protocol-Version", l.version)
	if l.session != "" {
		req.Header.Set("Mcp-Session-Id", l.session)
	}
	resp, err := l.client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			l.note(nil, err)
		}
		return true
	}
	streams := resp.StatusCode == http.StatusOK && isEventStream(resp.Header.Get("Content-Type"))
	var told bool
	var failed error
	switch {
	case streams:
		told, failed = l.read(bufio.NewScanner(resp.Body))
	case failsForNow(resp.StatusCode):
		failed = fmt.Errorf("the server answered the request for its reports with HTTP %d", resp.StatusCode)
	}
	if failed != nil && ctx.Err() == nil {
		l.note(nil, failed)
	}
	if err := resp.Body.Close(); err != nil {
		l.note(nil, err)
	}
	return !told && (streams || failed != nil)
}

func failsForNow(status int) bool {
	return mayAnswerLater(status) || status >= http.StatusInternalServerError && status != http.StatusNotImplemented
}

func (l listener) read(lines *bufio.Scanner) (told bool, err error) {
	lines.Buffer(nil, maxEventBytes)
	var event []byte
	for lines.Scan() {
		if data, ok := bytes.CutPrefix(lines.Bytes(), []byte("data:")); ok {
			if len(event)+len(data) >= maxEventBytes {
				return false, errEventTooLarge
			}
			event = append(append(event, data...), '\n')
			continue
		}
		if len(lines.Bytes()) > 0 || len(event) == 0 {
			continue
		}
		msg, err := jsonrpc.DecodeMessage(event)
		event = event[:0]
		l.note(msg, err)
		if notice, ok := msg.(*jsonrpc.Request); ok && notice.Method == toolsChanged {
			l.changed()
			return true, nil
		}
	}
	if errors.Is(lines.Err(), bufio.ErrTooLong) {
		return false, errEventTooLarge
	}
	return false, lines.Err()
}
