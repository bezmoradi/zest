package mcp

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	hiddenAnywhereFrom = 16

	formContentType  = "application/x-www-form-urlencoded"
	maxSentFormBytes = 1 << 20
)

var secretFields = []string{"client_secret", "code", "code_verifier", "refresh_token"}

type private struct {
	address string
	shown   []secret
	mu      sync.Mutex
	secrets []secret
}

func newPrivate(server Server) *private {
	p := &private{address: server.URL}
	for _, h := range server.Headers {
		p.add(h.Value)
	}
	u, err := url.Parse(server.URL)
	if err != nil || server.URL == "" {
		return p
	}
	base := strings.TrimRight(conversation.ShownURL(server.URL), "?#"+hiddenMark)
	for _, part := range []string{base, u.Scheme + "://" + u.Host, u.Host, u.Hostname(), "http://", "https://"} {
		if part != "" {
			p.shown = append(p.shown, newSecret(part, false))
		}
	}
	p.add(u.RawQuery, u.EscapedFragment(), u.Fragment)
	for pair := range strings.SplitSeq(u.RawQuery, "&") {
		name, value, named := strings.Cut(pair, "=")
		if !named {
			value = name
		}
		p.add(value)
		if plain, err := url.QueryUnescape(value); err == nil {
			p.add(plain)
		}
	}
	return p
}

func (p *private) add(texts ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, text := range texts {
		if text != "" && !slices.ContainsFunc(p.secrets, func(s secret) bool { return s.text == text }) {
			p.secrets = append(p.secrets, newSecret(text, utf8.RuneCountInString(text) < hiddenAnywhereFrom))
		}
	}
}

func (p *private) known() []secret {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.secrets)
}

func (p *private) hide(text string) string {
	if p.address != "" {
		shown := conversation.ShownURL(p.address)
		text = strings.ReplaceAll(text, p.address, shown)
		text = strings.ReplaceAll(text, sentURL(p.address), shown)
	}
	return hideIn(text, p.known(), p.shown)
}

func (p *private) hideLong(text string) string {
	long := slices.DeleteFunc(p.known(), func(s secret) bool { return s.wholeWord })
	return hideIn(text, long, nil)
}

func (p *private) hideURL(address string) string {
	shown := conversation.ShownURL(address)
	if address == p.address || address == sentURL(p.address) {
		return shown
	}
	return p.hideLong(shown)
}

type notingTransport struct {
	base    http.RoundTripper
	private *private
}

func (t notingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.private.note(req); err != nil {
		return nil, err
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	kind := resp.Header.Get("Content-Type")
	if !succeeded(resp.StatusCode) || answersMCP(kind) || req.URL.String() != sentURL(t.private.address) {
		return resp, nil
	}
	asked, err := expectsAnswer(req)
	if err != nil {
		return nil, errors.Join(err, resp.Body.Close())
	}
	if !asked {
		return resp, nil
	}
	mediaType, _, _ := strings.Cut(kind, ";")
	return nil, errors.Join(&foreignAnswerError{mediaType: t.private.hide(strings.TrimSpace(mediaType))}, resp.Body.Close())
}

func succeeded(status int) bool {
	return status >= http.StatusOK && status < http.StatusMultipleChoices
}

func answersMCP(contentType string) bool {
	kind, _, err := mime.ParseMediaType(contentType)
	return err == nil && (kind == "application/json" || kind == "text/event-stream")
}

func expectsAnswer(req *http.Request) (bool, error) {
	if req.Method != http.MethodPost || req.GetBody == nil {
		return false, nil
	}
	body, err := req.GetBody()
	if err != nil {
		return false, err
	}
	sent, err := io.ReadAll(body)
	if err = errors.Join(err, body.Close()); err != nil {
		return false, err
	}
	msg, err := jsonrpc.DecodeMessage(sent)
	if err != nil {
		return false, err
	}
	call, ok := msg.(*jsonrpc.Request)
	return ok && call.IsCall(), nil
}

type foreignAnswerError struct {
	mediaType string
}

func (e *foreignAnswerError) Error() string {
	if e.mediaType == "" {
		return "it answered without saying what kind of content it sent, not as an MCP server does; check the server's url"
	}
	return fmt.Sprintf("it answered with %q, not as an MCP server does; check the server's url", e.mediaType)
}

func (p *private) note(req *http.Request) error {
	_, credentials, _ := strings.Cut(req.Header.Get("Authorization"), " ")
	p.add(credentials)
	if _, password, ok := req.BasicAuth(); ok {
		p.add(password)
		if plain, err := url.QueryUnescape(password); err == nil {
			p.add(plain)
		}
	}
	kind, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || kind != formContentType || req.GetBody == nil {
		return nil
	}
	body, err := req.GetBody()
	if err != nil {
		return err
	}
	sent, err := io.ReadAll(io.LimitReader(body, maxSentFormBytes))
	if err != nil {
		return err
	}
	form, err := url.ParseQuery(string(sent))
	if err != nil {
		return err
	}
	for _, field := range secretFields {
		p.add(form[field]...)
	}
	return body.Close()
}
