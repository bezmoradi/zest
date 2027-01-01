package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	maxKeyHeaders        = 16
	MaxKeyVariableBytes  = 64
	MaxHeaderSchemeBytes = 20
	signInHeader         = "Authorization"
)

var (
	keyVariable  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	headerScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z-]*$`)

	reservedHeaders        = []string{"Accept", "Accept-Encoding", "Connection", "Content-Encoding", "Content-Length", "Content-Type", "Expect", "Host", "Keep-Alive", "Last-Event-Id", "Referer", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "User-Agent"}
	reservedHeaderPrefixes = []string{"mcp-", "proxy-"}
)

type KeyHeader struct {
	Name     string
	Variable string
	Scheme   string
}

func CheckKeyHeaderCount(count int) error {
	if count > maxKeyHeaders {
		return fmt.Errorf("may hold at most %d headers, got %d", maxKeyHeaders, count)
	}
	return nil
}

func (h KeyHeader) Line(key string) string {
	if h.Scheme == "" {
		return key
	}
	return h.Scheme + " " + key
}

func (h KeyHeader) SignsIn() bool {
	return strings.EqualFold(h.Name, signInHeader)
}

func SignInKey(headers []KeyHeader) (KeyHeader, bool) {
	if i := slices.IndexFunc(headers, KeyHeader.SignsIn); i >= 0 {
		return headers[i], true
	}
	return KeyHeader{}, false
}

type SecretVariable struct {
	Name string
	For  string
}

func (h KeyHeader) TakesAnother(secrets []SecretVariable) (SecretVariable, bool) {
	if i := slices.IndexFunc(secrets, func(s SecretVariable) bool { return s.Name == h.Variable }); i >= 0 {
		return secrets[i], true
	}
	return SecretVariable{}, false
}

func HeadersSent[H any](headers []H, line func(H) (name, value string)) map[string]string {
	sent := map[string]string{}
	for _, header := range headers {
		name, value := line(header)
		if name = strings.ToLower(name); sent[name] == "" {
			sent[name] = value
		}
	}
	return sent
}

func ReservedHeader(name string) bool {
	return slices.ContainsFunc(reservedHeaders, func(reserved string) bool { return strings.EqualFold(reserved, name) }) ||
		slices.ContainsFunc(reservedHeaderPrefixes, func(prefix string) bool { return strings.HasPrefix(strings.ToLower(name), prefix) })
}

func ValidKeyVariable(name string) bool {
	return len(name) <= MaxKeyVariableBytes && keyVariable.MatchString(name)
}

func ValidHeaderScheme(scheme string) bool {
	return len(scheme) <= MaxHeaderSchemeBytes && headerScheme.MatchString(scheme)
}

type ToolChoice struct {
	Only   []string
	Except []string
}

func (c ToolChoice) TwoWays() bool {
	return len(c.Only) > 0 && len(c.Except) > 0
}

func (c ToolChoice) Offers(tool string) bool {
	if len(c.Only) > 0 {
		return slices.Contains(c.Only, tool)
	}
	return !slices.Contains(c.Except, tool)
}

func (c ToolChoice) Equal(other ToolChoice) bool {
	return slices.Equal(c.Only, other.Only) && slices.Equal(c.Except, other.Except)
}
