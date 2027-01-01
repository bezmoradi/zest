package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/bezmoradi/zest/internal/adapters/browserlogin"
	"github.com/bezmoradi/zest/internal/adapters/hide"
)

const callbackPath = "/callback"

var ErrNoSignIn = errors.New("the server didn't ask for a sign-in, so there is nothing to save")

type SignInConfig struct {
	Server       Server
	Tokens       *TokenFile
	ClientSecret string
	Screen       browserlogin.Screen
	Env          []string
	Version      string
	Escapes      hide.Escapes
}

type SignInResult struct {
	Tools   int
	PageErr error
}

func SignIn(ctx context.Context, cfg SignInConfig) (res SignInResult, err error) {
	if cfg.Server.URL == "" {
		return SignInResult{}, fmt.Errorf("%s is a program Zest starts, not a remote server, so it has no sign-in", cfg.Server.Name)
	}
	if cfg.Server.Problem != nil {
		return SignInResult{}, fmt.Errorf("signing in to %s failed: %w", cfg.Server.Name, cfg.Server.Problem)
	}
	origin, err := url.Parse(cfg.Server.URL)
	if err != nil {
		return SignInResult{}, fmt.Errorf("reading the address of server %s: %w", cfg.Server.Name, err)
	}
	browser, err := browserlogin.Listen(callbackPath)
	if err != nil {
		return SignInResult{}, err
	}
	defer func() {
		pageErr, cerr := browser.Close()
		if cerr != nil {
			err = errors.Join(err, cerr)
		}
		if err == nil {
			res.PageErr = pageErr
		}
	}()

	private := &private{keys: hide.Keys{Escapes: cfg.Escapes}}
	private.add(cfg.ClientSecret)
	private.addKeys(cfg.Server.Headers)
	atProxy := &proxyNote{}
	noteOf := func(context.Context) *proxyNote {
		if ctx.Err() != nil {
			return &proxyNote{}
		}
		return atProxy
	}
	noted := metadataTransport{base: withHeaders(notingTransport{base: newHTTPClient().Transport, private: private, address: cfg.Server.URL}, origin, cfg.Server.Headers)}
	client := &http.Client{Transport: proxyWatch{base: noted, note: noteOf}}
	var mu sync.Mutex
	var saved *newSignIn
	asking := &signInHandler{client: client, server: cfg.Server}
	once := &oneSignIn{}
	handlerCfg := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:         browser.RedirectURL(),
		Client:              client,
		RequestRefreshToken: true,
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			once.asked = true
			values, err := browser.Ask(ctx, args.URL, cfg.Screen, cfg.Env)
			if err != nil {
				return nil, err
			}
			if err := browserlogin.Refusal(values); err != nil {
				return nil, err
			}
			private.add(values.Get("code"))
			return &auth.AuthorizationResult{Code: values.Get("code"), State: values.Get("state"), Iss: values.Get("iss")}, nil
		},
		NewTokenSource: func(sourceCtx context.Context, oc *oauth2.Config, tok *oauth2.Token) (oauth2.TokenSource, error) {
			mu.Lock()
			defer mu.Unlock()
			saved = &newSignIn{
				server: cfg.Server.Name,
				ctx:    context.WithValue(ctx, oauth2.HTTPClient, sourceCtx.Value(oauth2.HTTPClient)),
				tokens: cfg.Tokens,
				current: Credentials{
					URL:          cfg.Server.URL,
					ClientID:     oc.ClientID,
					ClientSecret: oc.ClientSecret,
					TokenURL:     oc.Endpoint.TokenURL,
					Resource:     asking.named(),
					AuthStyle:    oc.Endpoint.AuthStyle,
					Token:        tok,
				},
				private: private,
			}
			return saved, nil
		},
	}
	if cfg.Server.ClientID != "" {
		pre := &oauthex.ClientCredentials{ClientID: cfg.Server.ClientID, Issuer: cfg.Server.Issuer}
		if cfg.ClientSecret != "" {
			pre.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: cfg.ClientSecret}
		}
		handlerCfg.PreregisteredClient = pre
	} else {
		handlerCfg.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs:            []string{browser.RedirectURL()},
			ClientName:              "Zest",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			ResponseTypes:           []string{"code"},
			TokenEndpointAuthMethod: "none",
		}}
	}
	handler, err := auth.NewAuthorizationCodeHandler(handlerCfg)
	if err != nil {
		return SignInResult{}, fmt.Errorf("setting up the sign-in: %w", err)
	}
	asking.library = handler
	once.OAuthHandler = asking
	transport := &sdk.StreamableClientTransport{Endpoint: cfg.Server.URL, HTTPClient: client, OAuthHandler: once, DisableStandaloneSSE: true}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "zest", Version: cfg.Version}, nil).Connect(ctx, transport, nil)
	if err != nil {
		return SignInResult{}, signInFailure(ctx, cfg.Server.Name, private, once.failure(), atProxy, err)
	}
	tools, listErr := session.ListTools(ctx, nil)
	closeErr := session.Close()
	if err := errors.Join(listErr, closeErr); err != nil {
		return SignInResult{}, fmt.Errorf("listing the tools of %s after signing in: %w", cfg.Server.Name, plainError{err: err, private: private})
	}
	mu.Lock()
	source := saved
	mu.Unlock()
	if source == nil {
		return SignInResult{}, ErrNoSignIn
	}
	if _, err := source.Token(); err != nil {
		return SignInResult{}, err
	}
	return SignInResult{Tools: len(tools.Tools)}, nil
}

type oneSignIn struct {
	auth.OAuthHandler
	mu     sync.Mutex
	asked  bool
	failed error
}

func (o *oneSignIn) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.failed != nil && (o.asked || wrongIssuer(o.failed)) {
		return errors.Join(o.failed, resp.Body.Close())
	}
	o.failed = o.OAuthHandler.Authorize(ctx, req, resp)
	return o.failed
}

func (o *oneSignIn) failure() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.failed
}

func signInFailure(ctx context.Context, server string, private *private, failed error, atProxy *proxyNote, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && atProxy.clause() != "" {
		return fmt.Errorf("signing in to %s failed%s", server, atProxy.clause())
	}
	if ended := browserlogin.Ended(ctx, server); ended != nil {
		return ended
	}
	if missing, ok := errors.AsType[*IssuerMissingError](failed); ok {
		return missing
	}
	if failed != nil {
		return fmt.Errorf("signing in to %s failed: %s", server, strings.TrimRight(plain(failed, private), ": \n"))
	}
	return fmt.Errorf("signing in to %s failed: %w", server, plainError{err: err, private: private})
}
