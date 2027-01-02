package mcp

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"golang.org/x/oauth2"

	"github.com/bezmoradi/zest/internal/adapters/hide"
)

const (
	hiddenMark       = "…"
	shortestSecret   = 4
	formContentType  = "application/x-www-form-urlencoded"
	eventStream      = "text/event-stream"
	maxSentFormBytes = 1 << 20
)

var (
	secretFields  = []string{"client_secret", "code", "code_verifier", "refresh_token"}
	percentEscape = regexp.MustCompile(`%[0-9A-F]{2}`)
)

type private struct {
	keys      hide.Keys
	mu        sync.Mutex
	spellings []string
}

func (p *private) add(texts ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, text := range texts {
		if utf8.RuneCountInString(text) >= shortestSecret {
			p.spellings = append(p.spellings, spellings(text)...)
		}
	}
	slices.SortFunc(p.spellings, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b))
	})
	p.spellings = slices.Compact(p.spellings)
}

func spellings(text string) []string {
	quoted := strconv.QuoteToASCII(text)
	quoted = quoted[1 : len(quoted)-1]
	all := []string{text, quoted, strings.ReplaceAll(text, "/", `\/`), strings.ReplaceAll(quoted, "/", `\/`)}
	for _, escaped := range []string{url.QueryEscape(text), url.PathEscape(text)} {
		all = append(all, escaped, percentEscape.ReplaceAllStringFunc(escaped, strings.ToLower))
	}
	return all
}

func (p *private) addToken(token *oauth2.Token) {
	if token != nil {
		p.add(token.AccessToken, token.RefreshToken)
	}
}

func (p *private) addKeys(headers []Header) {
	for _, h := range headers {
		p.add(h.Key)
	}
}

func (p *private) hide(text string) string {
	return string(p.signIn().Bytes([]byte(p.withoutKeys(text))))
}

func (p *private) signIn() hide.Keys {
	p.mu.Lock()
	defer p.mu.Unlock()
	secrets := slices.Clone(p.spellings)
	return hide.Keys{Secrets: func() []string { return secrets }, Mark: hiddenMark, Escapes: p.keys.Escapes}
}

func (p *private) withoutKeys(text string) string {
	return string(p.keys.Bytes([]byte(text)))
}

type notingTransport struct {
	base    http.RoundTripper
	private *private
	address string
}

func (t notingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Referer") != "" {
		req = req.Clone(req.Context())
		req.Header.Del("Referer")
	}
	if err := t.private.note(req); err != nil {
		return nil, err
	}
	if firstAddress(req) != sentURL(t.address) {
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
	return nil, errors.Join(&foreignAnswerError{mediaType: t.private.hide(strings.TrimSpace(mediaType))}, resp.Body.Close())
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
	return err == nil && (kind == "application/json" || kind == eventStream)
}

func isEventStream(contentType string) bool {
	kind, _, err := mime.ParseMediaType(contentType)
	return err == nil && kind == eventStream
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
	kind, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || kind != formContentType {
		return nil
	}
	if _, encoded, ok := strings.Cut(req.Header.Get("Authorization"), " "); ok {
		p.add(encoded)
	}
	if _, password, ok := req.BasicAuth(); ok {
		secret, err := url.QueryUnescape(password)
		if err != nil {
			return err
		}
		p.add(secret)
	}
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
		p.add(form[field]...)
	}
	return body.Close()
}
