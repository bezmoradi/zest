package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"
)

const (
	callbackPath   = "/callback"
	callbackHeader = 10 * time.Second
	shutdownWait   = 5 * time.Second
	callbackPage   = "Zest has your answer; you can close this tab.\n"
)

var ErrNoSignIn = errors.New("the server didn't ask for a sign-in, so there is nothing to save")

type SignInConfig struct {
	Server       Server
	Tokens       *TokenFile
	ClientSecret string
	Show         func(address string) error
	Version      string
}

type SignInResult struct {
	Tools   int
	PageErr error
}

type callback struct {
	result *auth.AuthorizationResult
	err    error
	page   chan error
}

func SignIn(ctx context.Context, cfg SignInConfig) (res SignInResult, err error) {
	if cfg.Server.URL == "" {
		return SignInResult{}, fmt.Errorf("%s is a program Zest starts, not a remote server, so it has no sign-in", cfg.Server.Name)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return SignInResult{}, fmt.Errorf("listening for the browser's answer: %w", err)
	}
	redirect := "http://" + listener.Addr().String() + callbackPath
	answers := make(chan callback, 1)
	srv := &http.Server{Handler: callbackHandler(answers), ReadHeaderTimeout: callbackHeader}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(listener) }()
	var mu sync.Mutex
	var pages []chan error
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownWait)
		defer cancel()
		if serr := srv.Shutdown(shutdown); serr != nil {
			if cerr := srv.Close(); cerr != nil {
				err = errors.Join(err, fmt.Errorf("stopping the listener for the browser's answer: %w", errors.Join(serr, cerr)))
			}
		}
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, page := range pages {
			select {
			case pageErr := <-page:
				res.PageErr = errors.Join(res.PageErr, pageErr)
			default:
			}
		}
	}()

	client := newHTTPClient()
	var saved *newSignIn
	handlerCfg := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:         redirect,
		Client:              client,
		RequestRefreshToken: true,
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			if problem := addressProblem(args.URL); problem != "" {
				return nil, fmt.Errorf("the server's sign-in address %s, so Zest won't open it", problem)
			}
			if err := cfg.Show(args.URL); err != nil {
				return nil, err
			}
			select {
			case answer := <-answers:
				mu.Lock()
				pages = append(pages, answer.page)
				mu.Unlock()
				return answer.result, answer.err
			case err := <-serveErr:
				return nil, fmt.Errorf("waiting for the browser's answer: %w", err)
			case <-ctx.Done():
				return nil, fmt.Errorf("waiting for the browser's answer: %w", ctx.Err())
			}
		},
		NewTokenSource: func(ctx context.Context, oc *oauth2.Config, tok *oauth2.Token) (oauth2.TokenSource, error) {
			creds := Credentials{
				URL:          cfg.Server.URL,
				ClientID:     oc.ClientID,
				ClientSecret: oc.ClientSecret,
				TokenURL:     oc.Endpoint.TokenURL,
				AuthStyle:    oc.Endpoint.AuthStyle,
				Scopes:       oc.Scopes,
				Token:        tok,
			}
			source := &newSignIn{
				server: cfg.Server.Name,
				base:   oc.TokenSource(ctx, tok),
				save: func(tok *oauth2.Token) error {
					creds.Token = tok
					return cfg.Tokens.Save(cfg.Server.Name, creds)
				},
			}
			mu.Lock()
			saved = source
			mu.Unlock()
			return source, nil
		},
	}
	if cfg.Server.ClientID != "" {
		pre := &oauthex.ClientCredentials{ClientID: cfg.Server.ClientID}
		if cfg.ClientSecret != "" {
			pre.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: cfg.ClientSecret}
		}
		handlerCfg.PreregisteredClient = pre
	} else {
		handlerCfg.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs:            []string{redirect},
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
	once := &oneSignIn{OAuthHandler: handler}
	transport := &sdk.StreamableClientTransport{Endpoint: cfg.Server.URL, HTTPClient: client, OAuthHandler: once, DisableStandaloneSSE: true}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "zest", Version: cfg.Version}, nil).Connect(ctx, transport, nil)
	if err != nil {
		return SignInResult{}, signInFailure(ctx, cfg.Server.Name, once.failure(), err)
	}
	tools, listErr := session.ListTools(ctx, nil)
	closeErr := session.Close()
	if err := errors.Join(listErr, closeErr); err != nil {
		return SignInResult{}, fmt.Errorf("listing the tools of %s after signing in: %w", cfg.Server.Name, err)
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
	failed error
}

func (o *oneSignIn) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.failed != nil {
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

func signInFailure(ctx context.Context, server string, failed, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return fmt.Errorf("signing in to %s was stopped", server)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("signing in to %s ended: no answer came back from the browser in time", server)
	case failed != nil:
		return fmt.Errorf("signing in to %s failed: %s", server, strings.TrimRight(failed.Error(), ": \n"))
	}
	return fmt.Errorf("signing in to %s: %w", server, err)
}

func callbackHandler(answers chan<- callback) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+callbackPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		answer := callback{result: &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}}
		if problem := q.Get("error"); problem != "" {
			answer = callback{err: fmt.Errorf("the server refused the sign-in: %s %s", problem, q.Get("error_description"))}
		} else if answer.result.Code == "" {
			answer = callback{err: errors.New("the browser came back without a sign-in code")}
		}
		answer.page = make(chan error, 1)
		select {
		case answers <- answer:
		default:
			http.Error(w, "Zest already has an answer for this sign-in.", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		var pageErr error
		if _, err := io.WriteString(w, callbackPage); err != nil {
			pageErr = fmt.Errorf("the browser didn't get Zest's page saying it has the answer: %w", err)
		}
		answer.page <- pageErr
	})
	return mux
}

func addressProblem(address string) string {
	u, err := url.Parse(address)
	switch {
	case err != nil || u.Host == "":
		return "isn't a web address"
	case u.Scheme == "https":
		return ""
	case u.Scheme == "http":
		if ip := net.ParseIP(u.Hostname()); (ip != nil && ip.IsLoopback()) || u.Hostname() == "localhost" {
			return ""
		}
	}
	return "isn't https, or http on this machine"
}
