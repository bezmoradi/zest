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

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const maxResponseBytes = 16 << 20

var ErrSignInNeeded = errors.New("it needs you to sign in")

type SignInError struct {
	Err    error
	WayOut string
}

func (e *SignInError) Error() string {
	return fmt.Sprintf("%v: %s", e.Err, e.WayOut)
}

func (e *SignInError) OwnWords() []string {
	return []string{e.WayOut}
}

func loginCommand(server string) string {
	return fmt.Sprintf("run `zest mcp login %s`", server)
}

func (e *SignInError) Unwrap() error {
	return e.Err
}

type storedSignIn struct {
	server Server
}

var _ auth.OAuthHandler = (*storedSignIn)(nil)

func (s *storedSignIn) TokenSource(context.Context) (oauth2.TokenSource, error) {
	return nil, nil
}

func (s *storedSignIn) Authorize(_ context.Context, _ *http.Request, resp *http.Response) error {
	_, copyErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
	closeErr := resp.Body.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return fmt.Errorf("reading the refusal of server %s: %w", s.server.Name, err)
	}
	return refusedSignIn(s.server, resp.StatusCode)
}

func refusedSignIn(server Server, status int) *SignInError {
	named := server.keyHeaders()
	if key, ok := conversation.SignInKey(named); ok {
		return &SignInError{
			Err:    &KeyError{Problem: fmt.Sprintf("it refused the key in the environment variable %s, which its %s header sends, with HTTP %d %s", key.Variable, key.Name, status, http.StatusText(status))},
			WayOut: "set the variable to a key it takes, then start Zest again",
		}
	}
	wayOut := loginCommand(server.Name)
	if server.Editor {
		wayOut = fmt.Sprintf("Zest signs in only to servers in your config file, so add %s there and %s, or have the editor send a header that signs in", server.Name, wayOut)
	}
	if len(named) > 0 {
		wayOut += fmt.Sprintf(", or check the key in the environment variable %s, which its %s header sends", named[0].Variable, named[0].Name)
	}
	return &SignInError{Err: ErrSignInNeeded, WayOut: wayOut}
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
	return &SignInError{Err: fmt.Errorf("its sign-in expired and couldn't be renewed: %w", plainError{err: err, private: private}), WayOut: loginCommand(server)}
}

func (c *Client) savedSignIn(server Server, private *private) (*savedSource, error) {
	if _, signsIn := conversation.SignInKey(server.keyHeaders()); signsIn || server.Editor {
		return nil, nil
	}
	origin, err := url.Parse(server.URL)
	if err != nil {
		return nil, fmt.Errorf("reading the address of server %s: %w", server.Name, err)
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
		client:  renewalClient(proxyWatch{base: withHeaders(notingTransport{base: c.http.Transport, private: private, address: server.URL}, origin, server.Headers), note: renewalProxy}),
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
	origin, err := url.Parse(server.URL)
	if err != nil {
		return nil, fmt.Errorf("reading the address of server %s: %w", server.Name, err)
	}
	transport := withHeaders(notingTransport{base: c.http.Transport, private: private, address: server.URL}, origin, server.Headers)
	if saved != nil {
		transport = signedInTransport{base: transport, origin: conversation.Origin(origin), saved: saved}
	}
	return &http.Client{Transport: transport}, nil
}

func withHeaders(base http.RoundTripper, origin *url.URL, headers []Header) http.RoundTripper {
	if len(headers) == 0 {
		return base
	}
	return headerTransport{base: base, origin: conversation.Origin(origin), headers: headers}
}

type headerTransport struct {
	base    http.RoundTripper
	origin  string
	headers []Header
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if conversation.Origin(req.URL) != t.origin {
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
