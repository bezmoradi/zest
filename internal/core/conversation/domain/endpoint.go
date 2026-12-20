package domain

import (
	"errors"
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

func Endpoint(base string) (*url.URL, error) {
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
	case u.Scheme == "https":
		return u, nil
	case u.Scheme == "http" && slices.Contains(loopbackHosts, u.Hostname()):
		return u, nil
	}
	return nil, errors.New("it must use https (http is allowed only for 127.0.0.1, ::1 and localhost)")
}
