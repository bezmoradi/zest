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

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const resourceMetadataPath = "/.well-known/oauth-protected-resource"

type signInHandler struct {
	*auth.AuthorizationCodeHandler
	client *http.Client
}

var _ auth.OAuthHandler = signInHandler{}

func (h signInHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	if req.URL.RawQuery == "" && !req.URL.ForceQuery {
		return h.AuthorizationCodeHandler.Authorize(ctx, req, resp)
	}
	answers := &metadataAnswers{byAddress: map[string]metadataAnswer{}}
	ctx = context.WithValue(ctx, metadataKey{}, answers)
	found, err := h.findResource(ctx, answers, req.URL, resp.Header)
	if err != nil {
		return errors.Join(err, resp.Body.Close())
	}
	req = req.Clone(ctx)
	req.URL = &found.server
	if found.hint != "" {
		described := *resp
		described.Header = resp.Header.Clone()
		described.Header["Www-Authenticate"] = append([]string{found.challenge()}, resp.Header.Values("WWW-Authenticate")...)
		resp = &described
	}
	return h.AuthorizationCodeHandler.Authorize(ctx, req, resp)
}

type namedResource struct {
	server url.URL
	hint   string
}

func (r namedResource) challenge() string {
	return `Bearer resource_metadata="` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(r.hint) + `"`
}

func (h signInHandler) findResource(ctx context.Context, answers *metadataAnswers, address *url.URL, header http.Header) (namedResource, error) {
	challenges, err := oauthex.ParseWWWAuthenticate(header.Values("WWW-Authenticate"))
	if err != nil {
		return namedResource{}, fmt.Errorf("reading how the server asks for a sign-in: %w", err)
	}
	bare := *address
	bare.RawQuery, bare.ForceQuery = "", false
	wellKnown := withPath(*address, resourceMetadataPath+"/"+strings.TrimLeft(address.Path, "/"))
	for _, place := range []string{metadataHint(challenges), wellKnown.String()} {
		for _, server := range []url.URL{*address, bare} {
			named, err := h.names(ctx, answers, place, server)
			if err != nil {
				return namedResource{}, err
			}
			if named {
				return namedResource{server: server, hint: place}, nil
			}
		}
	}
	root := withPath(*address, resourceMetadataPath)
	named, err := h.names(ctx, answers, root.String(), withPath(*address, ""))
	if err != nil {
		return namedResource{}, err
	}
	if named {
		return namedResource{server: *address}, nil
	}
	return namedResource{server: bare}, nil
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

func (h signInHandler) names(ctx context.Context, answers *metadataAnswers, place string, server url.URL) (bool, error) {
	if place == "" {
		return false, nil
	}
	answers.lastStatus = 0
	_, err := oauthex.GetProtectedResourceMetadata(ctx, place, server.String(), h.client)
	if err == nil {
		return true, nil
	}
	if failed, ok := errors.AsType[*url.Error](err); ok {
		return false, fmt.Errorf("asking how to name the server in the sign-in: %w", failed)
	}
	if status := answers.lastStatus; mayAnswerLater(status) {
		return false, fmt.Errorf("couldn't tell how to name the server in the sign-in: its metadata at %s was answered HTTP %d %s; try again", conversation.ShownURL(place), status, http.StatusText(status))
	}
	return false, nil
}

func mayAnswerLater(status int) bool {
	return status >= http.StatusInternalServerError || status == http.StatusTooManyRequests || status == http.StatusRequestTimeout
}

type metadataKey struct{}

type metadataAnswers struct {
	byAddress  map[string]metadataAnswer
	lastStatus int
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

type askOnceTransport struct {
	base http.RoundTripper
}

func (t askOnceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	answers, signingIn := req.Context().Value(metadataKey{}).(*metadataAnswers)
	if !signingIn || req.Method != http.MethodGet {
		return t.base.RoundTrip(req)
	}
	address := req.URL.String()
	answer, known := answers.byAddress[address]
	if !known {
		resp, err := t.base.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(resp.Body)
		if err = errors.Join(err, resp.Body.Close()); err != nil {
			return nil, err
		}
		answer = metadataAnswer{status: resp.StatusCode, header: resp.Header, body: body}
		answers.byAddress[address] = answer
	}
	answers.lastStatus = answer.status
	return answer.response(req), nil
}
