package network

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

const maxIdleConns = 100

type ProxyFunc func(*http.Request) (*url.URL, error)

type ProxyNaming func(*http.Transport) http.RoundTripper

type Web struct{ shared http.RoundTripper }

type WebCall struct {
	Method  string
	URL     *url.URL
	Headers [][]string
	Body    []byte
}

type WebAnswer struct {
	Status  int
	Headers [][]string
	Body    []byte
	URL     string
	Remote  string
}

type Refused struct{ Problem domain.DoorError }

func (e *Refused) Error() string { return e.Problem.Message }

func NewWeb(proxy ProxyFunc, named ProxyNaming) *Web {
	dialer := &net.Dialer{Timeout: domain.MaxDoorDialWait, KeepAlive: domain.MaxDoorDialWait}
	return &Web{shared: named(&http.Transport{
		Proxy:                  proxy,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           maxIdleConns,
		IdleConnTimeout:        domain.MaxDoorIdleWait,
		TLSHandshakeTimeout:    domain.MaxDoorTLSWait,
		ExpectContinueTimeout:  time.Second,
		MaxResponseHeaderBytes: domain.MaxDoorHTTPHeaders,
	})}
}

type asking struct {
	web    *domain.WebRequest
	shared http.RoundTripper
}

func (a asking) RoundTrip(req *http.Request) (*http.Response, error) {
	_, refusal := a.web.Ask(req.URL)
	if refusal == nil {
		return a.shared.RoundTrip(req)
	}
	err := error(&Refused{Problem: refusal.Problem})
	if req.Body != nil {
		err = errors.Join(err, req.Body.Close())
	}
	return nil, err
}

func followWhatTheCoreAllows(*http.Request, []*http.Request) error { return nil }

func (w *Web) Send(ctx context.Context, web *domain.WebRequest, call WebCall) (_ WebAnswer, err error) {
	var answer WebAnswer
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		answer.Remote = info.Conn.RemoteAddr().String()
	}})
	request, err := http.NewRequestWithContext(ctx, call.Method, call.URL.String(), bytes.NewReader(call.Body))
	if err != nil {
		return answer, &Refused{Problem: domain.DoorError{Code: domain.DoorBadRequest, Message: err.Error()}}
	}
	for _, h := range call.Headers {
		request.Header.Add(h[0], h[1])
	}
	client := &http.Client{Transport: asking{web: web, shared: w.shared}, CheckRedirect: followWhatTheCoreAllows}
	resp, err := client.Do(request)
	if err != nil {
		return answer, err
	}
	defer func() {
		if cerr := resp.Body.Close(); err == nil {
			err = cerr
		}
	}()
	answer.Status, answer.URL = resp.StatusCode, resp.Request.URL.String()
	answer.Body, err = io.ReadAll(io.LimitReader(resp.Body, domain.MaxDoorHTTPBody+1))
	names := make([]string, 0, len(resp.Header))
	for name := range resp.Header {
		names = append(names, name)
	}
	slices.Sort(names)
	answer.Headers = [][]string{}
	for _, name := range names {
		for _, v := range resp.Header[name] {
			answer.Headers = append(answer.Headers, []string{name, v})
		}
	}
	return answer, err
}
