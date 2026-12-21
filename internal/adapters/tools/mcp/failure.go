package mcp

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

const rejectedByTransport = -32005

func requestFailure(err error, address string) (*url.Error, bool) {
	ue, ok := errors.AsType[*url.Error](err)
	if !ok || address == "" || ue.URL != address {
		return nil, false
	}
	return ue, true
}

func unreachable(ue *url.Error) bool {
	op, ok := errors.AsType[*net.OpError](ue)
	if ok && op.Op == "dial" {
		return true
	}
	_, dns := errors.AsType[*net.DNSError](ue)
	return dns
}

func plain(err error, address string) string {
	if ue, ok := requestFailure(err, address); ok {
		switch {
		case errors.Is(ue, syscall.ECONNREFUSED):
			return "nothing is listening at " + address
		case unreachable(ue):
			if dns, isDNS := errors.AsType[*net.DNSError](ue); isDNS {
				return fmt.Sprintf("the host %s wasn't found", dns.Name)
			}
			return "Zest couldn't connect to " + address
		}
		return fmt.Sprintf("the request to %s failed: %v", address, ue.Err)
	}
	if wire, ok := errors.AsType[*jsonrpc.Error](err); ok && wire.Code != rejectedByTransport {
		return wire.Message
	}
	if code, ok := answeredStatus(err); ok {
		return fmt.Sprintf("it answered HTTP %d %s", code, http.StatusText(code))
	}
	return err.Error()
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
