package otel

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	envCollector     = "OTEL_EXPORTER_OTLP_"
	varCertificate   = "CERTIFICATE"
	varClientCert    = "CLIENT_CERTIFICATE"
	varClientKey     = "CLIENT_KEY"
	tracesSignal     = "TRACES_"
	metricsSignal    = "METRICS_"
	idleCollectorFor = 90 * time.Second
)

var redirects = []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect}

func collectorClient(s Settings, signal string) (*http.Client, error) {
	trusted := &tls.Config{MinVersion: tls.VersionTLS12}
	for _, prefix := range []string{envCollector, envCollector + signal} {
		if err := readCertificates(s.Getenv, prefix, trusted); err != nil {
			return nil, err
		}
	}
	return &http.Client{
		Timeout:       exportTimeout,
		Transport:     &http.Transport{Proxy: s.Proxy, TLSClientConfig: trusted, ForceAttemptHTTP2: true, IdleConnTimeout: idleCollectorFor},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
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
