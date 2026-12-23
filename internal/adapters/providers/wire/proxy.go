package wire

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
)

const (
	environmentProxy   = "the proxy the environment names"
	checkProxyKind     = "; check whether its address starts with http, https or socks5"
	aroundProxy        = "; to go around it, list the server in NO_PROXY"
	proxyConnectOp     = "proxyconnect"
	socksConnectOp     = "socks connect"
	socksLoginRefused  = "username/password authentication failed"
	socksLoginUnusable = "invalid username/password"
	socksNoLoginAgreed = "no acceptable authentication methods"
	socksNotAllowed    = "unknown error connection not allowed by ruleset"
	socksReplyPrefix   = "unknown error "
	socksScheme        = "socks5"
	unreadableAnswer   = "malformed "
	proxyTimedOut      = "the connection to " + environmentProxy + timedOut
	closedProblem      = environmentProxy + " closed the connection without an answer" + checkProxyKind
	unreadableProblem  = environmentProxy + " didn't answer like a proxy" + checkProxyKind
)

type ProxyError struct {
	problem string
	cause   error
}

func (e *ProxyError) Error() string { return e.problem }

func (e *ProxyError) ProxyProblem() string { return e.problem }

func (e *ProxyError) Unwrap() error { return e.cause }

func NamesProxy(err error) bool {
	_, named := errors.AsType[*ProxyError](err)
	return named
}

type proxyNaming struct {
	base *http.Transport
}

func NameProxy(base *http.Transport) http.RoundTripper {
	base.OnProxyConnectResponse = proxyAnswered
	return proxyNaming{base: base}
}

func (n proxyNaming) RoundTrip(req *http.Request) (*http.Response, error) {
	proxy, err := n.base.Proxy(req)
	if err != nil || proxy == nil {
		return n.base.RoundTrip(req)
	}
	wait := &proxyWait{}
	ctx := httptrace.WithClientTrace(context.WithValue(req.Context(), proxyWaitKey{}, wait), wait.trace(proxy))
	res, err := n.base.RoundTrip(req.WithContext(ctx))
	if err == nil {
		return res, nil
	}
	if problem := n.proxyProblem(req, err, wait.atProxy()); problem != "" {
		return res, &ProxyError{problem: problem, cause: err}
	}
	return res, err
}

func (n proxyNaming) proxyProblem(req *http.Request, err error, atProxy bool) string {
	if NamesProxy(err) {
		return ""
	}
	if req.Context().Err() != nil {
		if atProxy && outOfTime(req.Context()) {
			return proxyTimedOut
		}
		return ""
	}
	op, isOp := errors.AsType[*net.OpError](err)
	switch {
	case isOp && op.Op == proxyConnectOp && isClosed(err):
		return closedProblem
	case isOp && op.Op == proxyConnectOp:
		return connectionProblem(err, environmentProxy, environmentProxy, ", which is "+environmentProxy)
	case isOp && op.Op == socksConnectOp:
		return n.socksProblem(req, op)
	case atProxy && isClosed(err):
		return closedProblem
	case atProxy && isUnreadable(err):
		return unreadableProblem
	case atProxy:
		return connectionProblem(err, environmentProxy, environmentProxy, "")
	}
	return ""
}

func outOfTime(ctx context.Context) bool {
	limit, isLimit := errors.AsType[interface {
		error
		Timeout() bool
	}](context.Cause(ctx))
	return errors.Is(ctx.Err(), context.DeadlineExceeded) || isLimit && limit.Timeout()
}

func (n proxyNaming) socksProblem(req *http.Request, op *net.OpError) string {
	reason := op.Err.Error()
	switch {
	case reason == socksLoginRefused, reason == socksLoginUnusable:
		return loginRefused("")
	case reason == socksNoLoginAgreed:
		proxy, err := n.base.Proxy(req)
		if err != nil || proxy == nil {
			return environmentProxy + " asks for another way to sign in"
		}
		return loginProblem(proxy, req.URL.Scheme, "")
	case reason == socksNotAllowed:
		return connectRefused("")
	case strings.HasPrefix(reason, socksReplyPrefix):
		return connectFailed("")
	}
	if isClosed(op.Err) {
		return closedProblem
	}
	if isNetworkFailure(op.Err) {
		return connectionProblem(op.Err, environmentProxy, environmentProxy, "")
	}
	return unreadableProblem
}

type proxyWaitKey struct{}

type proxyWait struct {
	connecting atomic.Bool
	through    atomic.Bool
}

func (w *proxyWait) atProxy() bool {
	return w.connecting.Load() && !w.through.Load()
}

func (w *proxyWait) trace(proxy *url.URL) *httptrace.ClientTrace {
	trace := &httptrace.ClientTrace{
		GetConn: func(string) {
			w.through.Store(false)
			w.connecting.Store(true)
		},
		GotConn: func(httptrace.GotConnInfo) { w.connecting.Store(false) },
	}
	if strings.HasPrefix(proxy.Scheme, socksScheme) {
		trace.TLSHandshakeStart = func() { w.through.Store(true) }
	}
	return trace
}

func proxyAnswered(ctx context.Context, proxy *url.URL, _ *http.Request, res *http.Response) error {
	status := fmt.Sprintf(" (HTTP %d)", res.StatusCode)
	switch {
	case res.StatusCode == http.StatusOK:
		if wait, ok := ctx.Value(proxyWaitKey{}).(*proxyWait); ok {
			wait.through.Store(true)
		}
		return nil
	case res.StatusCode == http.StatusProxyAuthRequired:
		return &ProxyError{problem: loginProblem(proxy, "https", status)}
	case res.StatusCode >= http.StatusInternalServerError:
		return &ProxyError{problem: connectFailed(status)}
	}
	return &ProxyError{problem: connectRefused(status)}
}

func loginProblem(proxy *url.URL, scheme, status string) string {
	if proxy.User != nil {
		return loginRefused(status)
	}
	return fmt.Sprintf("%s asks for a user name and password%s; put them in %s_PROXY as %s://user:password@host:port", environmentProxy, status, strings.ToUpper(scheme), proxy.Scheme)
}

func loginRefused(status string) string {
	return environmentProxy + " doesn't accept the user name and password in its address" + status + "; check them"
}

func connectRefused(status string) string {
	return environmentProxy + " refused to connect to the server" + status + aroundProxy
}

func connectFailed(status string) string {
	return environmentProxy + " couldn't connect to the server" + status + aroundProxy
}

func isClosed(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.EPIPE)
}

func isUnreadable(err error) bool {
	return strings.HasPrefix(err.Error(), unreadableAnswer)
}

func isNetworkFailure(err error) bool {
	if _, isErrno := errors.AsType[syscall.Errno](err); isErrno {
		return true
	}
	failed, isNet := errors.AsType[net.Error](err)
	return isNet && failed.Timeout()
}
