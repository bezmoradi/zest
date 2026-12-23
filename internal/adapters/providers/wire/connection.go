package wire

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

const timedOut = " timed out"

func ConnectionFailure(err error) string {
	if proxy, ok := errors.AsType[*ProxyError](err); ok {
		return proxy.Error()
	}
	subject := "the API endpoint"
	at := subject
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		if u, perr := url.Parse(urlErr.URL); perr == nil && u.Host != "" {
			at = u.Host
			subject += " " + at
		}
	}
	return connectionProblem(err, subject, at, "")
}

func connectionProblem(err error, subject, at, lookedUp string) string {
	if refused, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "the TLS certificate of " + at + " " + certificateProblem(refused)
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
		return "nothing accepted the connection at " + at
	case errors.Is(err, syscall.ECONNRESET):
		return "the connection to " + at + " was reset"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "the network can't reach " + at
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "the connection closed before the response was complete"
	case errors.As(err, &record), errors.Is(err, http.ErrSchemeMismatch):
		return subject + " didn't answer with TLS; check whether its address starts with http or https"
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return "the connection to " + at + timedOut
	}
	return "the connection to " + at + " failed: " + innermost(err).Error()
}

func certificateProblem(refused *tls.CertificateVerificationError) string {
	invalid, isInvalid := errors.AsType[x509.CertificateInvalidError](refused.Err)
	_, isHostname := errors.AsType[x509.HostnameError](refused.Err)
	switch {
	case isInvalid && invalid.Reason == x509.Expired, outdated(refused.UnverifiedCertificates):
		return "has expired or isn't valid yet; if it should be valid, check this computer's clock"
	case isHostname:
		return "is for another host; check the address"
	}
	return "isn't trusted; if you know who issued it, add that issuer to this computer's trusted certificates"
}

func outdated(sent []*x509.Certificate) bool {
	if len(sent) == 0 {
		return false
	}
	now, leaf := time.Now(), sent[0]
	return now.Before(leaf.NotBefore) || now.After(leaf.NotAfter)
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
