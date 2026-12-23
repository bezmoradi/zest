package wire

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"syscall"
	"time"
)

const environmentProxy = "the proxy the environment names"

type ProxyRefusal struct {
	Status int
}

func (e *ProxyRefusal) Error() string {
	if e.Status == http.StatusProxyAuthRequired {
		return fmt.Sprintf("%s asks for a user name and password (HTTP %d)", environmentProxy, e.Status)
	}
	return fmt.Sprintf("%s refused to connect to the server (HTTP %d)", environmentProxy, e.Status)
}

func CheckProxyAnswer(_ context.Context, _ *url.URL, _ *http.Request, res *http.Response) error {
	if res.StatusCode == http.StatusOK {
		return nil
	}
	return &ProxyRefusal{Status: res.StatusCode}
}

func ConnectionFailure(err error) string {
	host := ""
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		if u, perr := url.Parse(urlErr.URL); perr == nil {
			host = u.Host
		}
	}
	at := ""
	if host != "" {
		at = " " + host
	}
	subject, lookedUp := "the API endpoint"+at, ""
	if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "proxyconnect" {
		subject, lookedUp = environmentProxy, ", which is "+environmentProxy
		at = " " + subject
	}
	if refusal, ok := errors.AsType[*ProxyRefusal](err); ok {
		return refusal.Error()
	}
	if refused, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "the TLS certificate of" + orElse(at, " the API endpoint") + " " + certificateProblem(refused)
	}
	var record tls.RecordHeaderError
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return "no host named " + dns.Name + " was found" + lookedUp
		}
		return "looking up the host " + dns.Name + " failed" + lookedUp
	case errors.Is(err, syscall.ECONNREFUSED):
		return "nothing accepted the connection at" + orElse(at, " the API endpoint")
	case errors.Is(err, syscall.ECONNRESET):
		return "the connection to" + orElse(at, " the API endpoint") + " was reset"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "the network can't reach" + orElse(at, " the API endpoint")
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "the connection closed before the response was complete"
	case errors.As(err, &record), errors.Is(err, http.ErrSchemeMismatch):
		return subject + " didn't answer with TLS; check whether its address starts with http or https"
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return "the connection to" + orElse(at, " the API endpoint") + " timed out"
	}
	return "the connection to" + orElse(at, " the API endpoint") + " failed: " + innermost(err).Error()
}

func certificateProblem(refused *tls.CertificateVerificationError) string {
	now := time.Now()
	outdated := func(c *x509.Certificate) bool { return now.Before(c.NotBefore) || now.After(c.NotAfter) }
	if slices.ContainsFunc(refused.UnverifiedCertificates, outdated) {
		return "has expired or isn't valid yet; if it should be valid, check this computer's clock"
	}
	if _, ok := errors.AsType[x509.HostnameError](refused.Err); ok {
		return "is for another host"
	}
	return "isn't trusted"
}

func innermost(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}

func orElse(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}
