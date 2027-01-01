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
	"time"
)

const (
	elsewhereKind = "http-elsewhere"
	certFileName  = "SSL_CERT_FILE"
	certLife      = time.Hour
)

type unreachable struct {
	upstream *url.URL
	client   *http.Client
	tls      *tls.Config
}

var tunnelled = map[string]func(api unreachable) func(net.Conn) error{
	crossedKind:   newCrossedTunnels,
	elsewhereKind: func(api unreachable) func(net.Conn) error { return api.answer },
}

func newTunnelled(answerer func(api unreachable) func(net.Conn) error) (standIn, func() error, error) {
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
	answer := answerer(unreachable{
		upstream: upstream,
		client:   &http.Client{Transport: &http.Transport{Proxy: nil}},
		tls:      &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
	})
	return standIn{proxy: "http", answer: answer, certFile: file.Name()}, remove, nil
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

func (u unreachable) answer(conn net.Conn) error {
	if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, tunnelOpen); err != nil {
		return err
	}
	inside := tls.Server(conn, u.tls)
	requests := bufio.NewReader(inside)
	for {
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
		if err := u.forward(inside, req, body); err != nil {
			return err
		}
	}
}

func (u unreachable) forward(to io.Writer, req *http.Request, body []byte) (err error) {
	out, err := http.NewRequest(req.Method, u.upstream.JoinPath(req.URL.Path).String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	out.Header = req.Header.Clone()
	removeHopHeaders(out.Header)
	res, err := u.client.Do(out)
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
