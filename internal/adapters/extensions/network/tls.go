package network

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"time"
)

const oldestTLS = tls.VersionTLS12

type ClientTLS struct{ config *tls.Config }

type ServerTLS struct{ config *tls.Config }

type TLSState struct {
	Version    string
	ServerName string
	ALPN       string
}

func NewClientTLS(serverName string, ca []byte, alpn []string) (*ClientTLS, error) {
	config := &tls.Config{ServerName: serverName, MinVersion: oldestTLS, NextProtos: alpn}
	if ca != nil {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("ca_pem holds no certificate that parses")
		}
		config.RootCAs = pool
	}
	return &ClientTLS{config: config}, nil
}

func NewServerTLS(certificate, key []byte, alpn []string) (*ServerTLS, error) {
	pair, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		return nil, err
	}
	return &ServerTLS{config: &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: oldestTLS, NextProtos: alpn}}, nil
}

func (c *Conn) StartClientTLS(ctx context.Context, with *ClientTLS, timeout time.Duration) (TLSState, error) {
	return c.handshake(ctx, tls.Client(c.conn, with.config), with.config.ServerName, timeout)
}

func (c *Conn) StartServerTLS(ctx context.Context, with *ServerTLS, timeout time.Duration) (TLSState, error) {
	return c.handshake(ctx, tls.Server(c.conn, with.config), "", timeout)
}

func (c *Conn) handshake(ctx context.Context, conn *tls.Conn, verifiedName string, timeout time.Duration) (TLSState, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := conn.HandshakeContext(ctx); err != nil {
		return TLSState{}, endedBy(ctx, err)
	}
	state := conn.ConnectionState()
	name := verifiedName
	if name == "" {
		name = state.ServerName
	}
	c.tls, c.conn = conn, conn
	return TLSState{Version: tlsVersion(state.Version), ServerName: name, ALPN: state.NegotiatedProtocol}, nil
}

func tlsVersion(v uint16) string {
	switch v {
	case tls.VersionTLS12:
		return "1.2"
	case tls.VersionTLS13:
		return "1.3"
	}
	return tls.VersionName(v)
}
