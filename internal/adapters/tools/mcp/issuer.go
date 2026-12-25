package mcp

import (
	"errors"
	"fmt"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type IssuerMissingError struct {
	Server string
	Named  string
}

func (e *IssuerMissingError) Setting() string {
	return "mcp.servers." + e.Server
}

func (e *IssuerMissingError) Error() string {
	return fmt.Sprintf("%s has a client_id but no issuer, the sign-in server you registered that app with, and Zest sends the app's client secret nowhere else. The server names %s", e.Setting(), e.Named)
}

type otherIssuerError struct {
	server Server
	named  string
}

func (e *otherIssuerError) Error() string {
	return fmt.Sprintf("it names %s as its sign-in server, not %s, which mcp.servers.%s.issuer names, so Zest sent nothing there", conversation.ShownURL(e.named), conversation.ShownURL(e.server.Issuer), e.server.Name)
}

func checkIssuer(server Server, named string) error {
	switch {
	case server.ClientID == "" || named == "":
		return nil
	case server.Issuer == "":
		return &IssuerMissingError{Server: server.Name, Named: named}
	case !sameIssuer(server.Issuer, named):
		return &otherIssuerError{server: server, named: named}
	}
	return nil
}

func wrongIssuer(err error) bool {
	_, missing := errors.AsType[*IssuerMissingError](err)
	_, other := errors.AsType[*otherIssuerError](err)
	return missing || other
}

func sameIssuer(a, b string) bool {
	return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/")
}
