package otel

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	envCollector     = "OTEL_EXPORTER_OTLP_"
	varCertificate   = "CERTIFICATE"
	varClientCert    = "CLIENT_CERTIFICATE"
	varClientKey     = "CLIENT_KEY"
	varTimeout       = "TIMEOUT"
	varCompression   = "COMPRESSION"
	compressionGzip  = "gzip"
	compressionNone  = "none"
	tracesSignal     = "TRACES_"
	metricsSignal    = "METRICS_"
	idleCollectorFor = 90 * time.Second
)

var redirects = []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect}

func collectorClient(s Settings, signal string) (*http.Client, error) {
	trusted := &tls.Config{MinVersion: tls.VersionTLS12}
	timeout := exportTimeout
	for _, prefix := range []string{envCollector, envCollector + signal} {
		if err := readCertificates(s.Getenv, prefix, trusted); err != nil {
			return nil, err
		}
		if err := checkCompression(s.Getenv, prefix); err != nil {
			return nil, err
		}
		set, err := readTimeout(s.Getenv, prefix)
		if err != nil {
			return nil, err
		}
		if set > 0 {
			timeout = set
		}
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: s.Proxy, TLSClientConfig: trusted, ForceAttemptHTTP2: true, IdleConnTimeout: idleCollectorFor},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

func checkCompression(getenv func(string) string, prefix string) error {
	switch text := strings.TrimSpace(getenv(prefix + varCompression)); strings.ToLower(text) {
	case "", compressionGzip, compressionNone:
		return nil
	default:
		return SettingError(fmt.Sprintf("%s is %q; it must be %q or %q\n%s", prefix+varCompression, text, compressionGzip, compressionNone, wayOff))
	}
}

func readTimeout(getenv func(string) string, prefix string) (time.Duration, error) {
	text := strings.TrimSpace(getenv(prefix + varTimeout))
	if text == "" {
		return 0, nil
	}
	milliseconds, err := strconv.ParseUint(text, 10, 32)
	if err != nil || milliseconds == 0 {
		return 0, SettingError(fmt.Sprintf("%s is %q; it must be a whole number of milliseconds from 1 to %d\n%s", prefix+varTimeout, text, uint32(math.MaxUint32), wayOff))
	}
	return time.Duration(milliseconds) * time.Millisecond, nil
}

func readCertificates(getenv func(string) string, prefix string, into *tls.Config) error {
	if file := strings.TrimSpace(getenv(prefix + varCertificate)); file != "" {
		pool, err := certificatesIn(file)
		if err != nil {
			return SettingError(fmt.Sprintf("%s names a file Zest can't use: %v\n%s", prefix+varCertificate, err, wayOff))
		}
		into.RootCAs = pool
	}
	certificate, key := strings.TrimSpace(getenv(prefix+varClientCert)), strings.TrimSpace(getenv(prefix+varClientKey))
	switch {
	case certificate == "" && key == "":
		return nil
	case certificate == "" || key == "":
		return SettingError(fmt.Sprintf("%s and %s go together, and only one is set\n%s", prefix+varClientCert, prefix+varClientKey, wayOff))
	}
	pair, err := tls.LoadX509KeyPair(certificate, key)
	if err != nil {
		return SettingError(fmt.Sprintf("%s and %s name files Zest can't use: %v\n%s", prefix+varClientCert, prefix+varClientKey, err, wayOff))
	}
	into.Certificates = []tls.Certificate{pair}
	return nil
}

func certificatesIn(file string) (*x509.CertPool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, errors.New(file + " holds no certificate")
	}
	return pool, nil
}

func redirected(detail string) bool {
	for _, status := range redirects {
		if strings.Contains(detail, fmt.Sprintf(": %d %s", status, http.StatusText(status))) {
			return true
		}
	}
	return false
}
