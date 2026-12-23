package main

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

const (
	crossedKind       = "http-crossed-tunnels"
	certFileName      = "SSL_CERT_FILE"
	tunnelOpen        = "HTTP/1.1 200 OK\r\n\r\n"
	sharedTunnel      = 1
	requestHeldBack   = 2
	requestCutOff     = 3
	tunnelAfterCut    = 3
	longestTunnelWait = 30 * time.Second
	certLife          = time.Hour
)

type crossedTunnels struct {
	upstream *url.URL
	client   *http.Client
	tls      *tls.Config
	mu       sync.Mutex
	tunnels  int
	asked    chan struct{}
	failed   chan struct{}
}

func newCrossedTunnels() (standIn, func() error, error) {
	upstream, err := upstreamURL(baseURLName)
	if err != nil {
		return standIn{}, nil, err
	}
	api, err := url.Parse(unreachableAPI)
	if err != nil {
		return standIn{}, nil, fmt.Errorf("reading %s: %w", unreachableAPI, err)
	}
	certPEM, cert, err := ownCertificate(api.Hostname())
	if err != nil {
		return standIn{}, nil, err
	}
	file, err := os.CreateTemp("", "zest-split-proxy-*.pem")
	if err != nil {
		return standIn{}, nil, fmt.Errorf("making the certificate file: %w", err)
	}
	remove := func() error { return os.Remove(file.Name()) }
	_, err = file.Write(certPEM)
	if err := errors.Join(err, file.Close()); err != nil {
		return standIn{}, nil, errors.Join(fmt.Errorf("writing the certificate file: %w", err), remove())
	}
	crossed := &crossedTunnels{
		upstream: upstream,
		client:   &http.Client{Transport: &http.Transport{Proxy: nil}},
		tls:      &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
		asked:    make(chan struct{}),
		failed:   make(chan struct{}),
	}
	return standIn{proxy: "http", answer: crossed.answer, certFile: file.Name()}, remove, nil
}

func ownCertificate(host string) ([]byte, tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, fmt.Errorf("making the certificate's key: %w", err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(now.UnixNano()),
		Subject:               pkix.Name{CommonName: "zest-split-proxy"},
		NotBefore:             now.Add(-certLife),
		NotAfter:              now.Add(certLife),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              []string{host},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, tls.Certificate{}, fmt.Errorf("signing the certificate: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

func (c *crossedTunnels) answer(conn net.Conn) error {
	if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
		return err
	}
	tunnel := c.nextTunnel()
	if tunnel != sharedTunnel {
		if err := await(c.failed, "a tunnel to be asked for after the shared one was cut"); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(conn, tunnelOpen); err != nil {
		return err
	}
	inside := tls.Server(conn, c.tls)
	requests := bufio.NewReader(inside)
	for request := 1; ; request++ {
		req, err := http.ReadRequest(requests)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return err
		}
		switch {
		case tunnel == sharedTunnel && request == requestHeldBack:
			if err := await(c.asked, "a second tunnel to be asked for"); err != nil {
				return err
			}
		case tunnel == sharedTunnel && request == requestCutOff:
			return nil
		}
		if err := c.forward(inside, req, body); err != nil {
			return err
		}
	}
}

func (c *crossedTunnels) nextTunnel() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tunnels++
	switch c.tunnels {
	case sharedTunnel + 1:
		close(c.asked)
	case tunnelAfterCut:
		close(c.failed)
	}
	return c.tunnels
}

func await(happened <-chan struct{}, what string) error {
	select {
	case <-happened:
		return nil
	case <-time.After(longestTunnelWait):
		return fmt.Errorf("waited %s for %s", longestTunnelWait, what)
	}
}

func (c *crossedTunnels) forward(to io.Writer, req *http.Request, body []byte) (err error) {
	out, err := http.NewRequest(req.Method, c.upstream.JoinPath(req.URL.Path).String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	out.Header = req.Header.Clone()
	removeHopHeaders(out.Header)
	res, err := c.client.Do(out)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	removeHopHeaders(res.Header)
	whole := &http.Response{StatusCode: res.StatusCode, ProtoMajor: 1, ProtoMinor: 1, Header: res.Header, Body: io.NopCloser(bytes.NewReader(answer)), ContentLength: int64(len(answer))}
	return whole.Write(to)
}
