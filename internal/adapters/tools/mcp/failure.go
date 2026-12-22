package mcp

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const rejectedByTransport = -32005

func requestFailure(err error, address string) (*url.Error, bool) {
	post, ok := errors.AsType[*url.Error](err)
	if !ok || address == "" || post.URL != address {
		return nil, false
	}
	return post, true
}

func unreachable(post *url.Error) bool {
	op, ok := errors.AsType[*net.OpError](post)
	if ok && op.Op == "dial" {
		return true
	}
	_, dns := errors.AsType[*net.DNSError](post)
	return dns
}

type shownError struct {
	err     error
	address string
}

func (e shownError) Error() string {
	text := e.err.Error()
	addresses := []string{e.address}
	if sent, ok := errors.AsType[*url.Error](e.err); ok {
		addresses = append(addresses, sent.URL)
	}
	for _, address := range addresses {
		if address != "" {
			text = strings.ReplaceAll(text, address, conversation.ShownURL(address))
		}
	}
	return text
}

func (e shownError) Unwrap() error {
	return e.err
}

type plainError struct {
	err     error
	address string
}

func (e plainError) Error() string {
	address := e.address
	if sent, ok := errors.AsType[*url.Error](e.err); ok {
		address = sent.URL
	}
	return plain(e.err, address)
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

func plain(err error, address string) string {
	if post, ok := requestFailure(err, address); ok {
		shown := conversation.ShownURL(address)
		if problem, viaProxy := proxyFailure(post); viaProxy {
			return fmt.Sprintf("Zest couldn't reach %s through the proxy the environment names: %s", shown, problem)
		}
		switch {
		case errors.Is(post, syscall.ECONNREFUSED):
			return "nothing is listening at " + shown
		case unreachable(post):
			if dns, isDNS := errors.AsType[*net.DNSError](post); isDNS {
				return fmt.Sprintf("the host %s wasn't found", dns.Name)
			}
			return "Zest couldn't connect to " + shown
		}
		return fmt.Sprintf("the request to %s failed: %v", shown, post.Err)
	}
	if wire, ok := errors.AsType[*jsonrpc.Error](err); ok && wire.Code != rejectedByTransport {
		return wire.Message
	}
	if code, ok := answeredStatus(err); ok {
		return fmt.Sprintf("it answered HTTP %d %s", code, http.StatusText(code))
	}
	return shownError{err: err, address: address}.Error()
}

func answeredStatus(err error) (int, bool) {
	text := err.Error()
	for code := http.StatusBadRequest; code <= http.StatusNetworkAuthenticationRequired; code++ {
		if status := http.StatusText(code); status != "" && strings.HasSuffix(text, ": "+status) {
			return code, true
		}
	}
	return 0, false
}
