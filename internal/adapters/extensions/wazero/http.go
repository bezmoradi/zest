package wazero

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	dialTimeout     = 30 * time.Second
	idleTimeout     = 90 * time.Second
	tlsTimeout      = 10 * time.Second
	maxIdleConns    = 100
	maxMethodLength = 32
	tokenChars      = "!#$%&'*+-.^_`|~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

type httpRequest struct {
	Method         *string     `json:"method"`
	URL            *string     `json:"url"`
	Headers        *[][]string `json:"headers"`
	BodyBase64     *string     `json:"body_base64"`
	TimeoutSeconds *int        `json:"timeout_seconds"`
}

type hostRefused struct{ host string }

func (e *hostRefused) Error() string { return "the host " + e.host + " isn't granted" }

type proxyFailure interface {
	error
	ProxyProblem() string
}

type ProxyFunc func(*http.Request) (*url.URL, error)

type ProxyNaming func(*http.Transport) http.RoundTripper

func newHTTPTransport(proxy ProxyFunc) *http.Transport {
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: dialTimeout}
	return &http.Transport{
		Proxy:                  proxy,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           maxIdleConns,
		IdleConnTimeout:        idleTimeout,
		TLSHandshakeTimeout:    tlsTimeout,
		ExpectContinueTimeout:  time.Second,
		MaxResponseHeaderBytes: domain.MaxDoorHTTPHeaders,
	}
}

func normalizeHost(host string) (string, error) {
	for _, r := range host {
		if r >= 0x80 {
			return "", errors.New("a host name with a non-ASCII character; use its xn-- form")
		}
	}
	if strings.Contains(host, "%") {
		return "", errors.New("an IPv6 address with a zone")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return "", errors.New("an empty host")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addressHost(addr), nil
	}
	return host, nil
}

func addressHost(addr netip.Addr) string {
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return "[" + addr.String() + "]"
}

func hostGranted(host string, doors []permission.Door, kind permission.DoorKind) bool {
	_, ok := hostGrant(host, doors, kind)
	return ok
}

func hostGrant(host string, doors []permission.Door, kind permission.DoorKind) (string, bool) {
	i := slices.IndexFunc(doors, func(d permission.Door) bool {
		if d.Kind != kind {
			return false
		}
		switch {
		case d.Target == permission.AnyTarget:
			return true
		case strings.HasPrefix(d.Target, "*."):
			return strings.HasSuffix(host, d.Target[1:])
		}
		return d.Target == host
	})
	if i < 0 {
		return "", false
	}
	return doors[i].String(), true
}

func (d *doorCall) urlHost(raw *url.URL) (string, error) {
	if raw.Scheme != "http" && raw.Scheme != "https" {
		return "", fmt.Errorf("the scheme %q isn't http or https", raw.Scheme)
	}
	if raw.Host == "" {
		return "", errors.New("the URL has no host")
	}
	return normalizeHost(raw.Hostname())
}

func (d *doorCall) http(ctx context.Context, data []byte) doorAnswer {
	var req httpRequest
	if err := strict(data, &req); err != nil {
		return badRequest(err)
	}
	if req.Method == nil || *req.Method == "" || req.URL == nil {
		return refused(domain.DoorBadRequest, "method and url are needed")
	}
	if !httpToken(*req.Method) {
		return refused(domain.DoorBadRequest, "the method must be an HTTP token of at most %d characters", maxMethodLength)
	}
	target, err := url.Parse(*req.URL)
	if err != nil {
		return refused(domain.DoorBadRequest, "the URL doesn't parse: %s", firstLine(err.Error()))
	}
	host, err := d.urlHost(target)
	if err != nil {
		return refused(domain.DoorBadRequest, "%s", err.Error())
	}
	var body []byte
	if req.BodyBase64 != nil {
		if base64.StdEncoding.DecodedLen(len(*req.BodyBase64)) > domain.MaxDoorHTTPBody+2 {
			return refused(domain.DoorTooLarge, "the body is over %d bytes", domain.MaxDoorHTTPBody)
		}
		if body, err = base64.StdEncoding.DecodeString(*req.BodyBase64); err != nil {
			return refused(domain.DoorBadRequest, "body_base64 isn't base64: %s", err.Error())
		}
		if len(body) > domain.MaxDoorHTTPBody {
			return refused(domain.DoorTooLarge, "the body is %d bytes, over %d", len(body), domain.MaxDoorHTTPBody)
		}
	}
	headerBytes := 0
	var headers [][]string
	if req.Headers != nil {
		headers = *req.Headers
	}
	for _, h := range headers {
		if len(h) != 2 {
			return refused(domain.DoorBadRequest, "each header is [name, value]")
		}
		headerBytes += len(h[0]) + len(h[1])
	}
	if headerBytes > domain.MaxDoorHTTPHeaders {
		return refused(domain.DoorTooLarge, "the headers are %d bytes, over %d", headerBytes, domain.MaxDoorHTTPHeaders)
	}
	timeout, problem := d.timeout(req.TimeoutSeconds)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	use := domain.DoorUse{Door: permission.DoorHTTP, Method: *req.Method, URL: *req.URL, SentBytes: int64(len(body))}
	if a, closed := d.closed(ctx, permission.DoorHTTP, use); closed {
		return a
	}
	grant, granted := hostGrant(host, d.ext.Doors, permission.DoorHTTP)
	if !granted {
		use.Error, use.Message = domain.DoorDenied, "the host "+host+" isn't granted"
		return d.refuse(ctx, use)
	}
	use.Grant = grant
	if a, over := d.operation(); over {
		return a
	}
	started := time.Now()
	answer := d.send(ctx, &use, target, headers, body, timeout)
	use.Duration = time.Since(started)
	if answer.err != nil {
		use.Error, use.Message = answer.err.Code, answer.err.Message
	}
	d.record(ctx, use)
	return answer
}

func (d *doorCall) send(ctx context.Context, use *domain.DoorUse, target *url.URL, headers [][]string, body []byte, timeout time.Duration) doorAnswer {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	reqCtx = httptrace.WithClientTrace(reqCtx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		use.Remote = info.Conn.RemoteAddr().String()
	}})
	request, err := http.NewRequestWithContext(reqCtx, use.Method, target.String(), bytes.NewReader(body))
	if err != nil {
		return refused(domain.DoorBadRequest, "%s", firstLine(err.Error()))
	}
	for _, h := range headers {
		request.Header.Add(h[0], h[1])
	}
	client := &http.Client{Transport: d.session.transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) > domain.MaxDoorHTTPRedirects {
			return fmt.Errorf("stopped after %d redirects", domain.MaxDoorHTTPRedirects)
		}
		host, err := d.urlHost(next.URL)
		if err != nil {
			return err
		}
		if !hostGranted(host, d.ext.Doors, permission.DoorHTTP) {
			return &hostRefused{host: host}
		}
		return nil
	}}
	resp, err := client.Do(request)
	if err != nil {
		return d.sendFailure(ctx, reqCtx, err)
	}
	use.Status = resp.StatusCode
	got, err := io.ReadAll(io.LimitReader(resp.Body, domain.MaxDoorHTTPBody+1))
	if cerr := resp.Body.Close(); err == nil {
		err = cerr
	}
	use.ReceivedBytes = int64(len(got))
	if err != nil {
		return d.sendFailure(ctx, reqCtx, err)
	}
	if len(got) > domain.MaxDoorHTTPBody {
		return refused(domain.DoorTooLarge, "the response body is over %d bytes", domain.MaxDoorHTTPBody)
	}
	names := make([]string, 0, len(resp.Header))
	for name := range resp.Header {
		names = append(names, name)
	}
	slices.Sort(names)
	list := [][]string{}
	for _, name := range names {
		for _, v := range resp.Header[name] {
			list = append(list, []string{name, v})
		}
	}
	return doorAnswer{ok: map[string]any{
		"status": resp.StatusCode, "headers": list, "body_base64": base64.StdEncoding.EncodeToString(got), "url": resp.Request.URL.String(),
	}}
}

func (d *doorCall) sendFailure(ctx, reqCtx context.Context, err error) doorAnswer {
	if refusal, ok := errors.AsType[*hostRefused](err); ok {
		return refused(domain.DoorDenied, "redirected to %s, which isn't granted", refusal.host)
	}
	switch {
	case ctx.Err() != nil && d.timer.TimedOut():
		return refused(domain.DoorTimedOut, "the request's time ran out")
	case ctx.Err() != nil:
		return refused(domain.DoorCancelled, "cancelled")
	case reqCtx.Err() != nil:
		if proxy, ok := errors.AsType[proxyFailure](err); ok {
			return refused(domain.DoorTimedOut, "no answer within the timeout: %s", proxy.ProxyProblem())
		}
		return refused(domain.DoorTimedOut, "no answer within the timeout")
	}
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		err = urlErr.Err
	}
	return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
}

func httpToken(method string) bool {
	if len(method) > maxMethodLength {
		return false
	}
	for _, c := range []byte(method) {
		if !strings.ContainsRune(tokenChars, rune(c)) {
			return false
		}
	}
	return true
}
