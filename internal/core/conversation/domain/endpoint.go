package domain

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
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

var loopbackHosts = []string{"127.0.0.1", "::1", "localhost"}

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
		return nil, errors.New("it is not a valid URL")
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
