package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"golang.org/x/oauth2"
)

const maxResponseBytes = 16 << 20

var ErrSignInNeeded = errors.New("it needs you to sign in")

type SignInError struct {
	Server string
	Editor bool
	Err    error
}

func (e *SignInError) Error() string {
	if e.Editor {
		return fmt.Sprintf("%v: Zest signs in only to servers in your config file, so add %s there and run zest mcp login %s, or have the editor send a header that signs in", e.Err, e.Server, e.Server)
	}
	return fmt.Sprintf("%v: run zest mcp login %s", e.Err, e.Server)
}

func (e *SignInError) Unwrap() error {
	return e.Err
}

type storedSignIn struct {
	server string
	editor bool
}

var _ auth.OAuthHandler = (*storedSignIn)(nil)

func (s *storedSignIn) TokenSource(context.Context) (oauth2.TokenSource, error) {
	return nil, nil
}

func (s *storedSignIn) Authorize(_ context.Context, _ *http.Request, resp *http.Response) error {
	_, copyErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
	closeErr := resp.Body.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return fmt.Errorf("reading the refusal of server %s: %w", s.server, err)
	}
	return &SignInError{Server: s.server, Editor: s.editor, Err: ErrSignInNeeded}
}

type savedSource struct {
	turn    chan struct{}
	server  string
	url     string
	client  *http.Client
	tokens  *TokenFile
	current *oauth2.Token
	private *private
}

func (s *savedSource) token(ctx context.Context) (*oauth2.Token, error) {
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting to renew the sign-in of server %s: %w", s.server, ctx.Err())
	}
	if s.current.Valid() {
		return s.current, nil
	}
	var renewErr error
	tok, err := s.tokens.Renew(ctx, s.server, s.url, func(stored Credentials) *oauth2.Token {
		if stored.Token.Valid() {
			return stored.Token
		}
		fresh, err := stored.renewed(context.WithValue(ctx, oauth2.HTTPClient, s.client))
		renewErr = err
		return fresh
	})
	if renewErr != nil && ctx.Err() == nil {
		return nil, renewalError(s.server, renewErr, s.private)
	}
	if err = errors.Join(renewErr, err); err != nil {
		return nil, fmt.Errorf("renewing the sign-in of server %s: %w", s.server, err)
	}
	s.private.addToken(tok)
	s.current = tok
	return tok, nil
}

type newSignIn struct {
	mu      sync.Mutex
	server  string
	ctx     context.Context
	tokens  *TokenFile
	current Credentials
	saved   *oauth2.Token
	private *private
}

func (s *newSignIn) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.current.Token.Valid() {
		fresh, err := s.current.renewed(s.ctx)
		if err != nil {
			return nil, renewalError(s.server, err, s.private)
		}
		s.current.Token = fresh
	}
	tok := s.current.Token
	s.private.addToken(tok)
	if tok != s.saved {
		if err := s.tokens.Save(s.ctx, s.server, s.current); err != nil {
			return nil, fmt.Errorf("saving the sign-in of server %s: %w", s.server, err)
		}
		s.saved = tok
	}
	return tok, nil
}

func renewalError(server string, err error, private *private) error {
	return &SignInError{Server: server, Err: fmt.Errorf("its sign-in expired and couldn't be renewed: %w", plainError{err: err, private: private})}
}

func (c *Client) savedSignIn(server Server, private *private) (*savedSource, error) {
	if server.Editor {
		return nil, nil
	}
	creds, ok, err := c.cfg.Tokens.Load(server.Name, server.URL)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	private.addToken(creds.Token)
	private.add(creds.ClientSecret)
	return &savedSource{
		turn:    make(chan struct{}, 1),
		server:  server.Name,
		url:     server.URL,
		client:  renewalClient(proxyWatch{base: notingTransport{base: c.http.Transport, private: private, address: server.URL}, note: renewalProxy}),
		tokens:  c.cfg.Tokens,
		current: creds.Token,
		private: private,
	}, nil
}

type limitedTransport struct {
	base http.RoundTripper
}

func (t limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &limitedBody{ReadCloser: resp.Body, left: maxResponseBytes}
	return resp, nil
}

type limitedBody struct {
	io.ReadCloser
	left int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, fmt.Errorf("the server sent more than %d MiB in one reply", maxResponseBytes>>20)
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.ReadCloser.Read(p)
	b.left -= int64(n)
	return n, err
}

func newHTTPClient() *http.Client {
	return &http.Client{Transport: limitedTransport{base: http.DefaultTransport}}
}

func (c *Client) clientFor(server Server, private *private) (*http.Client, error) {
	saved, err := c.savedSignIn(server, private)
	if err != nil {
		return nil, err
	}
	var transport http.RoundTripper = notingTransport{base: c.http.Transport, private: private, address: server.URL}
	origin, err := url.Parse(server.URL)
	if err != nil {
		return nil, fmt.Errorf("reading the address of server %s: %w", server.Name, err)
	}
	if len(server.Headers) > 0 {
		transport = headerTransport{base: transport, scheme: origin.Scheme, host: origin.Host, headers: server.Headers}
	}
	if saved != nil {
		transport = signedInTransport{base: transport, origin: originOf(origin), saved: saved}
	}
	return &http.Client{Transport: transport}, nil
}

type headerTransport struct {
	base    http.RoundTripper
	scheme  string
	host    string
	headers []Header
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != t.scheme || req.URL.Host != t.host {
		return t.base.RoundTrip(req)
	}
	req = req.Clone(req.Context())
	for _, h := range t.headers {
		if req.Header.Get(h.Name) == "" {
			req.Header.Set(h.Name, h.Value)
		}
	}
	return t.base.RoundTrip(req)
}

var errRenewalRedirect = errors.New("the token endpoint answered with a redirect, which Zest doesn't follow when renewing a sign-in")

func renewalClient(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errRenewalRedirect
		},
	}
}
