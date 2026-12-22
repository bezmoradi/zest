package wire

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/url"
	"syscall"
)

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
		subject, lookedUp = "the proxy the environment names", ", which is the proxy the environment names"
		at = " " + subject
	}
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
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
	case errors.As(err, &unknownAuthority), errors.As(err, &hostname), errors.As(err, &invalid):
		return "the TLS certificate of" + orElse(at, " the API endpoint") + " isn't trusted"
	case errors.As(err, &record):
		return subject + " didn't answer with TLS; check whether its address starts with http or https"
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return "the connection to" + orElse(at, " the API endpoint") + " timed out"
	}
	return "the connection to" + orElse(at, " the API endpoint") + " failed: " + innermost(err).Error()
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
