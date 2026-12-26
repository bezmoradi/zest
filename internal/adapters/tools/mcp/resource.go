package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	resourceMetadataPath = "/.well-known/oauth-protected-resource"
	scopeRefused         = "insufficient_scope"
)

type signInHandler struct {
	library  *auth.AuthorizationCodeHandler
	client   *http.Client
	server   Server
	mu       sync.Mutex
	resource string
}

var _ auth.OAuthHandler = (*signInHandler)(nil)

func (h *signInHandler) TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	return h.library.TokenSource(ctx)
}

func (h *signInHandler) named() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resource
}

func (h *signInHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	challenges, err := oauthex.ParseWWWAuthenticate(resp.Header.Values("WWW-Authenticate"))
	if err != nil {
		return errors.Join(fmt.Errorf("reading how the server asks for a sign-in: %w", err), resp.Body.Close())
	}
	if resp.StatusCode == http.StatusForbidden && refusal(challenges) != scopeRefused {
		return h.library.Authorize(ctx, req, resp)
	}
	answers := &metadataAnswers{purpose: namingServer, byAddress: map[string]metadataAnswer{}}
	ctx = context.WithValue(ctx, metadataKey{}, answers)
	found, err := h.findResource(ctx, metadataHint(challenges), *req.URL)
	if err != nil {
		return errors.Join(err, resp.Body.Close())
	}
	if err := checkIssuer(h.server, found.issuer); err != nil {
		return errors.Join(err, resp.Body.Close())
	}
	h.mu.Lock()
	h.resource = found.resource.String()
	h.mu.Unlock()
	req = req.Clone(ctx)
	req.URL = &found.server
	if found.hinted {
		described := *resp
		described.Header = resp.Header.Clone()
		described.Header["Www-Authenticate"] = append([]string{found.challenge()}, resp.Header.Values("WWW-Authenticate")...)
		resp = &described
	}
	answers.purpose = findingSignIn
	if err := h.library.Authorize(ctx, req, resp); err != nil {
		if answers.failed != nil {
			return answers.failed
		}
		return err
	}
	return nil
}

func refusal(challenges []oauthex.Challenge) string {
	for _, c := range challenges {
		if strings.EqualFold(c.Scheme, "Bearer") && c.Params["error"] != "" {
			return c.Params["error"]
		}
	}
	return ""
}

type resourcePlace struct {
	metadata string
	server   url.URL
	resource url.URL
	hinted   bool
	issuer   string
}

func (p resourcePlace) challenge() string {
	return `Bearer resource_metadata="` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p.metadata) + `"`
}

func resourcePlaces(hint string, address, bare url.URL) []resourcePlace {
	var places []resourcePlace
	for _, metadata := range []string{hint, pathMetadata(address)} {
		if metadata != "" {
			places = append(places,
				resourcePlace{metadata: metadata, server: address, resource: address, hinted: true},
				resourcePlace{metadata: metadata, server: bare, resource: bare, hinted: true})
		}
	}
	return append(places,
		resourcePlace{metadata: rootMetadata(address), server: address, resource: withPath(address, "")},
		resourcePlace{metadata: pathMetadata(bare), server: bare, resource: bare},
		resourcePlace{metadata: rootMetadata(bare), server: bare, resource: withPath(bare, "")})
}

func (h *signInHandler) findResource(ctx context.Context, hint string, address url.URL) (resourcePlace, error) {
	bare := address
	bare.RawQuery, bare.ForceQuery = "", false
	for _, place := range resourcePlaces(hint, address, bare) {
		described, err := h.describes(ctx, place)
		if err != nil {
			return resourcePlace{}, err
		}
		if described != nil {
			if len(described.AuthorizationServers) > 0 {
				place.issuer = described.AuthorizationServers[0]
			}
			return place, nil
		}
	}
	root := withPath(bare, "")
	return resourcePlace{server: bare, resource: bare, issuer: root.String()}, nil
}

func (h *signInHandler) describes(ctx context.Context, place resourcePlace) (*oauthex.ProtectedResourceMetadata, error) {
	described, err := oauthex.GetProtectedResourceMetadata(ctx, place.metadata, place.resource.String(), h.client)
	if err == nil {
		return described, nil
	}
	if failed, ok := errors.AsType[*metadataFailure](err); ok {
		return nil, failed
	}
	if failed, ok := errors.AsType[*url.Error](err); ok {
		return nil, fmt.Errorf("asking how to name the server in the sign-in: %w", failed)
	}
	return nil, nil
}

func pathMetadata(address url.URL) string {
	address = withPath(address, resourceMetadataPath+"/"+strings.TrimLeft(address.Path, "/"))
	return address.String()
}

func rootMetadata(address url.URL) string {
	address = withPath(address, resourceMetadataPath)
	return address.String()
}

func withPath(address url.URL, path string) url.URL {
	address.Path, address.RawPath = path, ""
	return address
}

func metadataHint(challenges []oauthex.Challenge) string {
	var first string
	for _, c := range challenges {
		hint := c.Params["resource_metadata"]
		if hint != "" && strings.EqualFold(c.Scheme, "Bearer") {
			return hint
		}
		if first == "" {
			first = hint
		}
	}
	return first
}

func mayAnswerLater(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

type metadataPurpose struct {
	unknown string
	owner   string
}

var (
	namingServer  = metadataPurpose{unknown: "how to name the server in the sign-in", owner: "its"}
	findingSignIn = metadataPurpose{unknown: "where to sign in", owner: "the"}
)

type metadataFailure struct {
	purpose metadataPurpose
	address string
	status  int
	err     error
}

func (e *metadataFailure) Error() string {
	if e.err != nil {
		return fmt.Sprintf("couldn't tell %s: %v; try again", e.purpose.unknown, e.err)
	}
	return fmt.Sprintf("couldn't tell %s: %s metadata at %s was answered HTTP %d %s; try again", e.purpose.unknown, e.purpose.owner, conversation.ShownURL(e.address), e.status, http.StatusText(e.status))
}

func (e *metadataFailure) Unwrap() error {
	return e.err
}

func (e *metadataFailure) describe(private *private) string {
	if e.err == nil {
		return private.hide(e.Error())
	}
	problem := requestProblem(&url.Error{Op: http.MethodGet, URL: e.address, Err: e.err}, private)
	return fmt.Sprintf("couldn't tell %s: %s; try again", e.purpose.unknown, problem)
}

type metadataKey struct{}

type metadataAnswers struct {
	purpose   metadataPurpose
	byAddress map[string]metadataAnswer
	failed    *metadataFailure
}

type metadataAnswer struct {
	status int
	header http.Header
	body   []byte
}

func (a metadataAnswer) response(req *http.Request) *http.Response {
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", a.status, http.StatusText(a.status)),
		StatusCode:    a.status,
		Header:        a.header.Clone(),
		Body:          io.NopCloser(bytes.NewReader(a.body)),
		ContentLength: int64(len(a.body)),
		Request:       req,
	}
}

type metadataTransport struct {
	base http.RoundTripper
}

func (t metadataTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	answers, signingIn := req.Context().Value(metadataKey{}).(*metadataAnswers)
	if !signingIn || req.Method != http.MethodGet {
		return t.base.RoundTrip(req)
	}
	address := req.URL.String()
	answer, known := answers.byAddress[address]
	if !known {
		var err error
		answer, err = t.ask(req)
		if err == nil && answer.status == http.StatusInternalServerError {
			answer, err = t.ask(req)
		}
		if err != nil && req.Context().Err() != nil {
			return nil, err
		}
		if err != nil || mayAnswerLater(answer.status) {
			answers.failed = &metadataFailure{purpose: answers.purpose, address: address, status: answer.status, err: err}
			return nil, answers.failed
		}
		if answer.status >= http.StatusInternalServerError {
			answer.status = http.StatusNotFound
		}
		answers.byAddress[address] = answer
	}
	return answer.response(req), nil
}

func (t metadataTransport) ask(req *http.Request) (metadataAnswer, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return metadataAnswer{}, err
	}
	body, err := io.ReadAll(resp.Body)
	if err = errors.Join(err, resp.Body.Close()); err != nil {
		return metadataAnswer{}, err
	}
	return metadataAnswer{status: resp.StatusCode, header: resp.Header, body: body}, nil
}
