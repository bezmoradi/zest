package wire

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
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
)

type ProxyError struct {
	problem string
	cause   error
}

func (e *ProxyError) Error() string { return e.problem }

func (e *ProxyError) Unwrap() error { return e.cause }

type proxyNaming struct {
	base *http.Transport
}

func NameProxy(base *http.Transport) http.RoundTripper {
	base.GetProxyConnectHeader = askingProxy
	base.OnProxyConnectResponse = proxyAnswered
	return proxyNaming{base: base}
}

func (n proxyNaming) RoundTrip(req *http.Request) (*http.Response, error) {
	asked := &atomic.Bool{}
	res, err := n.base.RoundTrip(req.WithContext(context.WithValue(req.Context(), proxyAsked{}, asked)))
	if err == nil || req.Context().Err() != nil {
		return res, err
	}
	if problem := n.proxyProblem(req, err, asked.Load()); problem != "" {
		return res, &ProxyError{problem: problem, cause: err}
	}
	return res, err
}

func (n proxyNaming) proxyProblem(req *http.Request, err error, asked bool) string {
	if _, named := errors.AsType[*ProxyError](err); named {
		return ""
	}
	op, isOp := errors.AsType[*net.OpError](err)
	switch {
	case isOp && op.Op == proxyConnectOp && isClosed(err):
		return unansweredProblem(err)
	case isOp && op.Op == proxyConnectOp:
		return connectionProblem(err, environmentProxy, environmentProxy, ", which is "+environmentProxy)
	case isOp && op.Op == socksConnectOp:
		return n.socksProblem(req, op)
	case asked:
		return unansweredProblem(err)
	}
	return ""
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
	return unansweredProblem(op.Err)
}

type proxyAsked struct{}

func askingProxy(ctx context.Context, _ *url.URL, _ string) (http.Header, error) {
	setAsked(ctx, true)
	return nil, nil
}

func proxyAnswered(ctx context.Context, proxy *url.URL, _ *http.Request, res *http.Response) error {
	setAsked(ctx, false)
	status := fmt.Sprintf(" (HTTP %d)", res.StatusCode)
	switch {
	case res.StatusCode == http.StatusOK:
		return nil
	case res.StatusCode == http.StatusProxyAuthRequired:
		return &ProxyError{problem: loginProblem(proxy, "https", status)}
	case res.StatusCode >= http.StatusInternalServerError:
		return &ProxyError{problem: connectFailed(status)}
	}
	return &ProxyError{problem: connectRefused(status)}
}

func setAsked(ctx context.Context, asked bool) {
	if state, ok := ctx.Value(proxyAsked{}).(*atomic.Bool); ok {
		state.Store(asked)
	}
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

func unansweredProblem(err error) string {
	switch {
	case isClosed(err):
		return environmentProxy + " closed the connection without an answer" + checkProxyKind
	case isNetworkFailure(err):
		return connectionProblem(err, environmentProxy, environmentProxy, "")
	}
	return environmentProxy + " didn't answer like a proxy" + checkProxyKind
}

func isClosed(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.EPIPE)
}

func isNetworkFailure(err error) bool {
	if _, isErrno := errors.AsType[syscall.Errno](err); isErrno {
		return true
	}
	failed, isNet := errors.AsType[net.Error](err)
	return isNet && failed.Timeout()
}
