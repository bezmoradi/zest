package wazero

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/extensions/network"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type httpRequest struct {
	Method         *string     `json:"method"`
	URL            *string     `json:"url"`
	Headers        *[][]string `json:"headers"`
	BodyBase64     *string     `json:"body_base64"`
	TimeoutSeconds *int        `json:"timeout_seconds"`
}

type proxyFailure interface {
	error
	ProxyProblem() string
}

const methodChars = "!#$%&'*+-.^_`|~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func (d *doorCall) http(ctx context.Context, data []byte) doorAnswer {
	var req httpRequest
	if err := strict(data, &req); err != nil {
		return badRequest(err)
	}
	if req.Method == nil || *req.Method == "" || req.URL == nil {
		return refused(domain.DoorBadRequest, "method and url are needed")
	}
	if problem := domain.WebMethod(*req.Method, strings.Trim(*req.Method, methodChars) == ""); problem != nil {
		return doorAnswer{err: problem}
	}
	target, err := url.Parse(*req.URL)
	if err != nil {
		return refused(domain.DoorBadRequest, "the URL doesn't parse: %s", firstLine(err.Error()))
	}
	if _, err := domain.WebHost(target); err != nil {
		return refused(domain.DoorBadRequest, "%s", err.Error())
	}
	var body []byte
	if req.BodyBase64 != nil {
		var problem *domain.DoorError
		if body, problem = decoded("body_base64", *req.BodyBase64, domain.DoorPartBody); problem != nil {
			return doorAnswer{err: problem}
		}
	}
	var headers [][]string
	if req.Headers != nil {
		headers = *req.Headers
	}
	if slices.ContainsFunc(headers, func(header []string) bool { return len(header) != 2 }) {
		return refused(domain.DoorBadRequest, "each header is [name, value]")
	}
	if problem := domain.WebHeaders(headers); problem != nil {
		return doorAnswer{err: problem}
	}
	timeout, problem := domain.DoorTimeout(req.TimeoutSeconds, d.timer.Remaining())
	if problem != nil {
		return doorAnswer{err: problem}
	}
	use := domain.DoorUse{Door: permission.DoorHTTP, Method: *req.Method, URL: *req.URL, SentBytes: int64(len(body))}
	web := d.request.Web()
	grant, refusal := web.Ask(target)
	if refusal != nil {
		return d.refusal(ctx, use, refusal)
	}
	use.Grant = grant
	started := time.Now()
	answer := d.send(ctx, web, &use, network.WebCall{Method: use.Method, URL: target, Headers: headers, Body: body}, timeout)
	use.Duration = time.Since(started)
	if answer.err != nil {
		use.Error, use.Message = answer.err.Code, answer.err.Message
	}
	d.record(ctx, use)
	return answer
}

func (d *doorCall) send(ctx context.Context, web *domain.WebRequest, use *domain.DoorUse, call network.WebCall, timeout time.Duration) doorAnswer {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	got, err := d.session.web.Send(reqCtx, web, call)
	use.Remote, use.Status, use.ReceivedBytes = got.Remote, got.Status, int64(len(got.Body))
	if err != nil {
		return d.sendFailure(ctx, reqCtx, err)
	}
	if problem := domain.DoorPartAnswer.FitsAtLeast(len(got.Body)); problem != nil {
		return doorAnswer{err: problem}
	}
	return doorAnswer{ok: map[string]any{
		"status": got.Status, "headers": got.Headers, "body_base64": base64.StdEncoding.EncodeToString(got.Body), "url": got.URL,
	}}
}

func (d *doorCall) sendFailure(ctx, reqCtx context.Context, err error) doorAnswer {
	if refusal, ok := errors.AsType[*network.Refused](err); ok {
		return doorAnswer{err: &refusal.Problem}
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
