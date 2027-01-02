package mcp

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	rejectedByTransport = -32005
	redirectRefused     = "redirect not followed: "
	rejection           = "rejected by transport"
	afterRejection      = rejection + ": "
	endedUnanswered     = "request terminated without response"
)

var addressQuery = regexp.MustCompile(`(https?://[^\s"?]*\?)(?:\\.|[^\s"\\])+`)

func withoutQueries(text string) string {
	return addressQuery.ReplaceAllString(text, "${1}"+hiddenMark)
}

func overHTTP(err error, address string) bool {
	if _, answered := errors.AsType[*foreignAnswerError](err); answered {
		return false
	}
	if _, unsent := errors.AsType[*unsignedError](err); unsent {
		return false
	}
	post, ok := errors.AsType[*url.Error](err)
	return ok && address != "" && post.URL == sentURL(address)
}

func sentURL(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.String()
}

func unreachable(post *url.Error) bool {
	op, ok := errors.AsType[*net.OpError](post)
	if ok && op.Op == "dial" {
		return true
	}
	_, dns := errors.AsType[*net.DNSError](post)
	return dns
}

func neverTried(err error) bool {
	if _, unsigned := errors.AsType[*unsignedError](err); unsigned {
		return true
	}
	return !errors.Is(err, sdk.ErrConnectionClosed) && rejected(err)
}

func rejected(err error) bool {
	wire, ok := errors.AsType[*jsonrpc.Error](err)
	return ok && byTransport(wire)
}

func answeredError(err error) bool {
	wire, ok := errors.AsType[*jsonrpc.Error](err)
	return ok && !byTransport(wire)
}

func byTransport(wire *jsonrpc.Error) bool {
	return wire.Code == rejectedByTransport && wire.Message == rejection
}

func tracedText(err error, private *private) string {
	if refused, ok := tokenRefusal(err, private); ok {
		return refused
	}
	return private.hide(withoutQueries(err.Error()))
}

type plainError struct {
	err     error
	private *private
}

func (e plainError) Error() string {
	return plain(e.err, e.private)
}

func (e plainError) Unwrap() error {
	return e.err
}

func proxyFailure(post *url.Error) (string, bool) {
	op, ok := errors.AsType[*net.OpError](post)
	if !ok || op.Op != "proxyconnect" {
		return "", false
	}
	if dns, isDNS := errors.AsType[*net.DNSError](op); isDNS {
		return fmt.Sprintf("its host %s wasn't found", dns.Name), true
	}
	if _, isRecord := errors.AsType[tls.RecordHeaderError](op); isRecord {
		return "it didn't answer with TLS", true
	}
	if errors.Is(op, syscall.ECONNREFUSED) {
		return "nothing is listening there", true
	}
	return op.Err.Error(), true
}

func plain(err error, private *private) string {
	if signIn, ok := errors.AsType[*SignInError](err); ok {
		return signIn.Error()
	}
	if refused, ok := tokenRefusal(err, private); ok {
		return refused
	}
	if foreign, ok := errors.AsType[*foreignAnswerError](err); ok {
		return foreign.Error()
	}
	if failed, ok := errors.AsType[*metadataFailure](err); ok {
		return failed.describe(private)
	}
	if unsigned, ok := errors.AsType[*unsignedError](err); ok {
		return plain(unsigned.err, private)
	}
	post, sent := errors.AsType[*url.Error](err)
	if sent && strings.HasPrefix(post.Err.Error(), redirectRefused) {
		return fmt.Sprintf("it redirects to %s, which Zest doesn't follow; if you trust that address, set the server's url to it", private.hide(conversation.ShownURL(post.URL)))
	}
	if sent {
		return requestProblem(post, private)
	}
	if wire, ok := errors.AsType[*jsonrpc.Error](err); ok && answeredError(err) {
		return private.hide(wire.Message)
	}
	if code, ok := answeredStatus(err); ok {
		return fmt.Sprintf("it answered HTTP %d %s", code, http.StatusText(code))
	}
	if closed(err) {
		return "it closed the connection"
	}
	if withoutResult(err) {
		return "it answered without a result"
	}
	text := err.Error()
	if strings.Contains(text, endedUnanswered) {
		return "it ended its answer before the call's result"
	}
	if _, reason, ok := strings.Cut(text, afterRejection); ok {
		text = reason
	}
	return private.hide(withoutQueries(text))
}

func closed(err error) bool {
	return errors.Is(err, sdk.ErrConnectionClosed) || errors.Is(err, io.EOF) && !withoutResult(err)
}

func withoutResult(err error) bool {
	_, sent := errors.AsType[*url.Error](err)
	return !sent && errors.Is(err, io.EOF) && !errors.Is(err, sdk.ErrConnectionClosed)
}

func requestProblem(post *url.Error, private *private) string {
	shown := private.hide(conversation.ShownURL(post.URL))
	if problem, viaProxy := proxyFailure(post); viaProxy {
		return fmt.Sprintf("Zest couldn't reach %s through the proxy the environment names: %s", shown, problem)
	}
	switch {
	case errors.Is(post, syscall.ECONNREFUSED):
		return "nothing is listening at " + shown
	case unreachable(post):
		if dns, isDNS := errors.AsType[*net.DNSError](post); isDNS {
			return fmt.Sprintf("the host %s wasn't found", private.hide(dns.Name))
		}
		return "Zest couldn't connect to " + shown
	}
	return fmt.Sprintf("the request to %s failed: %s", shown, private.hide(withoutQueries(post.Err.Error())))
}

func tokenRefusal(err error, private *private) (string, bool) {
	refused, ok := errors.AsType[*oauth2.RetrieveError](err)
	if !ok {
		return "", false
	}
	text := "the server refused the token request"
	if refused.Response != nil {
		text = fmt.Sprintf("the token request was answered HTTP %d %s", refused.Response.StatusCode, http.StatusText(refused.Response.StatusCode))
	}
	said := strings.TrimSpace(refused.ErrorCode + " " + refused.ErrorDescription)
	if said != "" {
		text += ": " + private.hide(said)
	}
	return text, true
}

func answeredStatus(err error) (int, bool) {
	text := strings.TrimSuffix(err.Error(), ": "+rejection)
	for code := http.StatusBadRequest; code <= http.StatusNetworkAuthenticationRequired; code++ {
		if status := http.StatusText(code); status != "" && strings.HasSuffix(text, ": "+status) {
			return code, true
		}
	}
	return 0, false
}
