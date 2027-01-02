package domain

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	httpsPort = 443
	httpPort  = 80
)

type Server struct {
	Address string
	Port    int
}

func ServerOf(u *url.URL) Server {
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		port = httpsPort
		if u.Scheme == "http" {
			port = httpPort
		}
	}
	return Server{Address: u.Hostname(), Port: port}
}

func OriginOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	return Origin(u)
}

func Origin(u *url.URL) string {
	server := ServerOf(u)
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(server.Address), strconv.Itoa(server.Port))
}

var loopbackHosts = []string{"127.0.0.1", "::1", "localhost"}

func ShownURL(raw string) string {
	address, query, mark := raw, "", ""
	if at := strings.IndexAny(raw, "?#"); at >= 0 {
		address, mark, query = raw[:at], raw[at:at+1], raw[at+1:]
	}
	scheme, rest, whole := strings.Cut(address, "://")
	if whole && !strings.ContainsAny(scheme, "@/:") {
		scheme += "://"
	} else {
		scheme, rest = "", address
	}
	if strings.Contains(query, "@") {
		return scheme + "…"
	}
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		rest = "…" + rest[at:]
	}
	if mark != "" {
		mark += "…"
	}
	return scheme + rest + mark
}

func UnreadableURL(raw string) string {
	_, err := url.Parse(raw)
	if err == nil {
		return ""
	}
	if parseErr, ok := errors.AsType[*url.Error](err); ok && strings.Contains(raw, "://") && !strings.Contains(raw, "@") {
		return "isn't a URL Zest can read: " + parseErr.Err.Error()
	}
	return "isn't a URL Zest can read"
}

func usablePort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0
}

func Endpoint(base string) (*url.URL, error) {
	if base == "" {
		return nil, errors.New("it is empty; leave the key out for the provider's own address")
	}
	u, err := url.Parse(base)
	switch {
	case err != nil:
		return nil, errors.New("it " + UnreadableURL(base))
	case u.User != nil:
		return nil, errors.New("it must not hold a user name or password")
	case u.Host == "" || u.Opaque != "":
		return nil, errors.New("it has no host")
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return nil, errors.New("it must not have a query or fragment")
	case u.Port() != "" && !usablePort(u.Port()):
		return nil, fmt.Errorf("%s isn't a port, which is 1 to 65535", u.Port())
	case u.Scheme == "https":
		return u, nil
	case u.Scheme == "http" && slices.Contains(loopbackHosts, u.Hostname()):
		return u, nil
	}
	return nil, errors.New("it must use https (http is allowed only for 127.0.0.1, ::1 and localhost)")
}
