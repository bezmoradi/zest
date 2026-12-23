package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"mime"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"golang.org/x/oauth2"

	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	formContentType  = "application/x-www-form-urlencoded"
	maxSentFormBytes = 1 << 20
)

var secretFields = []string{"client_secret", "code", "code_verifier", "refresh_token"}

type private struct {
	sanitizer contracts.Sanitizer
	keys      hide.Keys
	address   string
	origin    string
	shown     []string
	mu        sync.Mutex
	values    []sentValue
}

func newPrivate(server Server, sanitizer contracts.Sanitizer, keys hide.Keys) *private {
	p := &private{sanitizer: sanitizer, keys: keys, address: server.URL}
	for _, h := range server.Headers {
		p.addHeader(h.Name, h.Value)
	}
	u, err := url.Parse(server.URL)
	if err != nil || server.URL == "" {
		return p
	}
	base := strings.TrimRight(conversation.ShownURL(server.URL), "?#"+hiddenMark)
	p.origin = originOf(u)
	for _, part := range []string{base, p.origin, u.Host, u.Hostname(), "http://", "https://"} {
		if part != "" {
			p.shown = append(p.shown, part)
		}
	}
	p.add(ordinary, unescaped(u.RawQuery)...)
	for pair := range strings.SplitSeq(u.RawQuery, "&") {
		name, value, named := strings.Cut(pair, "=")
		switch {
		case !named:
			p.add(ordinary, unescaped(name)...)
		case slices.ContainsFunc(unescaped(name), namesCredential):
			p.addEscaped(value)
		default:
			p.add(ordinary, unescaped(value)...)
		}
	}
	return p
}

func originOf(address *url.URL) string {
	return address.Scheme + "://" + address.Host
}

func unescaped(text string) []string {
	if plain, err := url.QueryUnescape(text); err == nil && plain != text {
		return []string{text, plain}
	}
	return []string{text}
}

func (p *private) addHeader(name, value string) {
	value = textproto.TrimString(value)
	if !namesCredential(name) {
		p.add(ordinary, value)
		return
	}
	p.add(credential, value)
	if http.CanonicalHeaderKey(name) == "Cookie" {
		for _, cookie := range pairs(value, ";") {
			p.addEscaped(cookie)
		}
		return
	}
	scheme, credentials, ok := splitScheme(value)
	if ok && (authorizes(name) || keyScheme(scheme)) {
		p.add(credential, credentials)
	}
	if ok && authorizes(name) {
		for _, part := range pairs(credentials, ",") {
			p.add(credential, part)
		}
	} else {
		p.addNamed(value)
	}
	if user, password, ok := basicPair(value); ok {
		p.add(credential, password)
		if ordinaryValue(password) {
			p.add(credential, user)
		}
	}
}

func (p *private) addNamed(value string) {
	if scheme, list, ok := splitScheme(value); ok && !strings.ContainsAny(scheme, "=,") {
		value = list
	}
	for name, part := range pairs(value, ",") {
		kind := ordinary
		if namesCredential(name) {
			kind = credential
		}
		p.add(kind, part)
	}
}

func (p *private) addTokenRequest(authorization string) {
	p.add(credential, authorization)
	if _, credentials, ok := splitScheme(authorization); ok {
		p.add(credential, credentials)
	}
	if _, password, ok := basicPair(authorization); ok {
		p.addEscaped(password)
	}
}

func pairs(text, separator string) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for pair := range strings.SplitSeq(text, separator) {
			name, value, _ := strings.Cut(pair, "=")
			value = strings.Trim(value, `" `)
			if strings.Trim(value, "=") != "" && !yield(strings.TrimSpace(name), value) {
				return
			}
		}
	}
}

func (p *private) addToken(token *oauth2.Token) {
	if token != nil {
		p.add(credential, token.AccessToken, token.RefreshToken)
	}
}

func (p *private) addEscaped(text string) {
	forms := unescaped(text)
	kind := credential
	if ordinaryValue(forms[len(forms)-1]) {
		kind = ordinary
	}
	p.add(kind, forms...)
}

func (p *private) add(kind valueKind, texts ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, text := range texts {
		v := sentValue{text: text, kind: kind}
		if ordinaryValue(text) {
			v.kind = ordinary
		}
		if strings.TrimSpace(text) != "" && !slices.Contains(p.values, v) {
			p.values = append(p.values, v)
		}
	}
}

func (p *private) credentials() []sentValue {
	return credentialsIn(p.all())
}

func credentialsIn(values []sentValue) []sentValue {
	var found []sentValue
	for _, v := range values {
		if v.kind == credential {
			found = append(found, v)
		}
	}
	return found
}

func (p *private) all() []sentValue {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.values)
}

func (p *private) hideCredentials(text string) string {
	return p.hide(text, p.credentials())
}

func (p *private) hideAll(text string) string {
	return p.hide(text, p.all())
}

func (p *private) hide(text string, values []sentValue) string {
	text = p.withoutKeys(text)
	if len(values) == 0 {
		return text
	}
	text = hideIn(context.Background(), text, values, p.shown)
	clean := p.sanitizer.Sanitize(text)
	if hidden := hideIn(context.Background(), clean, values, p.shown); hidden != clean {
		return hidden
	}
	return text
}

func (p *private) withoutKeys(text string) string {
	return string(p.keys.Bytes([]byte(text)))
}

type notingTransport struct {
	base    http.RoundTripper
	private *private
}

func (t notingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Referer") != "" {
		req = req.Clone(req.Context())
		req.Header.Del("Referer")
	}
	if err := t.private.note(req); err != nil {
		return nil, err
	}
	if firstAddress(req) != sentURL(t.private.address) {
		return t.base.RoundTrip(req)
	}
	asked, err := expectsAnswer(req)
	if err != nil {
		return nil, err
	}
	if !asked {
		return t.base.RoundTrip(req)
	}
	sending := deliveryOf(req.Context())
	sending.begin(req.Context())
	resp, err := t.base.RoundTrip(sending.following(req))
	if err != nil {
		sending.proxy.take(err)
		return nil, err
	}
	sending.status.Store(int64(resp.StatusCode))
	kind := resp.Header.Get("Content-Type")
	if !succeeded(resp.StatusCode) || answersMCP(kind) {
		return resp, nil
	}
	mediaType, _, _ := strings.Cut(kind, ";")
	return nil, errors.Join(&foreignAnswerError{mediaType: t.private.hideAll(strings.TrimSpace(mediaType))}, resp.Body.Close())
}

func firstAddress(req *http.Request) string {
	for req.Response != nil && req.Response.Request != nil {
		req = req.Response.Request
	}
	return req.URL.String()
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
	authorization := req.Header.Get("Authorization")
	kind, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || kind != formContentType {
		p.addHeader("Authorization", authorization)
		return nil
	}
	p.addTokenRequest(authorization)
	if req.GetBody == nil {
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
		p.add(credential, form[field]...)
	}
	return body.Close()
}
