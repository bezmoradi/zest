package mcp

import (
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

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	hiddenMark       = "…"
	wholeWordBelow   = 4
	formContentType  = "application/x-www-form-urlencoded"
	maxSentFormBytes = 1 << 20
)

var secretFields = []string{"client_secret", "code", "code_verifier", "refresh_token"}

type private struct {
	address string
	mu      sync.Mutex
	secrets []string
}

func newPrivate(server Server) *private {
	p := &private{address: server.URL}
	for _, h := range server.Headers {
		p.add(h.Value)
	}
	u, err := url.Parse(server.URL)
	if err != nil {
		return p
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

func (p *private) add(secrets ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, secret := range secrets {
		if secret != "" && !slices.Contains(p.secrets, secret) {
			p.secrets = append(p.secrets, secret)
		}
	}
}

func (p *private) hide(text string) string {
	if p.address != "" {
		shown := conversation.ShownURL(p.address)
		for _, address := range writtenForms(p.address, sentURL(p.address)) {
			text = strings.ReplaceAll(text, address, shown)
		}
	}
	p.mu.Lock()
	forms := writtenForms(p.secrets...)
	p.mu.Unlock()
	for _, form := range forms {
		text = hideForm(text, form)
	}
	return text
}

func (p *private) hideURL(address string) string {
	return p.hide(conversation.ShownURL(address))
}

func hideForm(text, form string) string {
	if len(form) >= wholeWordBelow {
		return strings.ReplaceAll(text, form, hiddenMark)
	}
	word := regexp.MustCompile(`(^|[^\pL\pN])` + regexp.QuoteMeta(form) + `($|[^\pL\pN])`)
	return word.ReplaceAllString(text, "${1}"+hiddenMark+"${2}")
}

func writtenForms(secrets ...string) []string {
	markup := strings.NewReplacer("&", `\u0026`, "<", `\u003c`, ">", `\u003e`)
	var forms []string
	for _, secret := range secrets {
		for _, form := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			quoted := strconv.Quote(form)
			quoted = quoted[1 : len(quoted)-1]
			forms = append(forms, form, quoted, markup.Replace(quoted))
		}
	}
	slices.SortFunc(forms, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(forms)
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
