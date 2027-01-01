package mcp

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"

	"golang.org/x/oauth2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const refusedGrant = "invalid_grant"

type unsignedError struct {
	err error
}

func (e *unsignedError) Error() string {
	return e.err.Error()
}

func (e *unsignedError) Unwrap() error {
	return e.err
}

type renewalKey struct{}

type renewal struct {
	failed atomic.Pointer[unsignedError]
	proxy  proxyNote
}

func withRenewal(ctx context.Context) (context.Context, *renewal) {
	r := &renewal{}
	return context.WithValue(ctx, renewalKey{}, r), r
}

func (r *renewal) stopped() bool {
	return r.failed.Load() != nil
}

func renewalProxy(ctx context.Context) *proxyNote {
	if r, ok := ctx.Value(renewalKey{}).(*renewal); ok {
		return &r.proxy
	}
	return &proxyNote{}
}

type signedInTransport struct {
	base   http.RoundTripper
	origin string
	saved  *savedSource
}

func (t signedInTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if conversation.Origin(req.URL) != t.origin {
		return t.base.RoundTrip(req)
	}
	token, err := t.token(req.Context())
	if err != nil {
		if req.Body != nil {
			err = errors.Join(err, req.Body.Close())
		}
		return nil, err
	}
	if token != nil {
		req = req.Clone(req.Context())
		req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	}
	return t.base.RoundTrip(req)
}

func (t signedInTransport) token(ctx context.Context) (*oauth2.Token, error) {
	asked, tracked := ctx.Value(renewalKey{}).(*renewal)
	if tracked {
		if failed := asked.failed.Load(); failed != nil {
			return nil, failed
		}
	}
	token, err := t.saved.token(ctx)
	if err == nil {
		return token, nil
	}
	if refused, ok := errors.AsType[*oauth2.RetrieveError](err); ok && refused.ErrorCode == refusedGrant {
		return nil, nil
	}
	unsigned := &unsignedError{err: err}
	if tracked {
		asked.failed.Store(unsigned)
	}
	return nil, unsigned
}
