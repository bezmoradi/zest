package wazero

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	immediateWait   = time.Millisecond
	tlsCloseWait    = time.Second
	maxUDPDatagram  = 1 << 16
	opRead          = "read"
	opWrite         = "write"
	opTLSUpgrade    = "tls_upgrade"
	opCloseWrite    = "close_write"
	opClose         = "close"
	fieldTLS        = "tls"
	fieldTimeoutMS  = "timeout_ms"
	fieldHandle     = "handle"
	fieldProtocol   = "protocol"
	fieldPort       = "port"
	fieldMaxBytes   = "max_bytes"
	fieldDataBase64 = "data_base64"
)

var netFields = map[string][]string{
	domain.NetOpConnect: {fieldProtocol, "host", fieldPort, fieldTLS, fieldTimeoutMS},
	domain.NetOpListen:  {fieldProtocol, "address", fieldPort, fieldTLS},
	domain.NetOpAccept:  {fieldHandle, fieldTimeoutMS},
	opRead:              {fieldHandle, fieldMaxBytes, fieldTimeoutMS},
	opWrite:             {fieldHandle, fieldDataBase64, "to", fieldTimeoutMS},
	opTLSUpgrade:        {fieldHandle, fieldTLS, fieldTimeoutMS},
	opCloseWrite:        {fieldHandle},
	opClose:             {fieldHandle},
}

type netRequest struct {
	Op         string  `json:"op"`
	Protocol   *string `json:"protocol"`
	Host       *string `json:"host"`
	Address    *string `json:"address"`
	Port       *int    `json:"port"`
	Handle     *int    `json:"handle"`
	TLS        *netTLS `json:"tls"`
	TimeoutMS  *int    `json:"timeout_ms"`
	MaxBytes   *int    `json:"max_bytes"`
	DataBase64 *string `json:"data_base64"`
	To         *string `json:"to"`
}

type netTLS struct {
	ServerName     *string   `json:"server_name"`
	CAPEM          *string   `json:"ca_pem"`
	ALPN           *[]string `json:"alpn"`
	CertificatePEM *string   `json:"certificate_pem"`
	KeyPEM         *string   `json:"key_pem"`
}

type netHandle struct {
	id       int
	door     permission.DoorKind
	use      domain.DoorUse
	started  time.Time
	conn     net.Conn
	tcp      *net.TCPConn
	tls      *tls.Conn
	packets  *net.UDPConn
	listener *net.TCPListener
	serveTLS *tls.Config
	parent   *netHandle
	peers    map[netip.AddrPort]bool
	eof      bool
}

func (h *netHandle) isListener() bool { return h.listener != nil || h.packets != nil }

type netHandles struct {
	next int
	open []*netHandle
}

func (d *doorCall) net(ctx context.Context, data []byte) doorAnswer {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(data, &fields); err != nil {
		return badRequest(err)
	}
	var req netRequest
	if err := strict(data, &req); err != nil {
		return badRequest(err)
	}
	allowed, ok := netFields[req.Op]
	if !ok {
		return refused(domain.DoorBadRequest, "op must be connect, listen, accept, read, write, tls_upgrade, close_write or close")
	}
	for name := range fields {
		if name != "op" && !slices.Contains(allowed, name) {
			return refused(domain.DoorBadRequest, "%s isn't a field of %s", name, req.Op)
		}
	}
	timeout, problem := d.netTimeout(req.TimeoutMS)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	switch req.Op {
	case domain.NetOpConnect:
		return d.netConnect(ctx, req, timeout)
	case domain.NetOpListen:
		return d.netListen(ctx, req)
	}
	h, answer := d.handleOf(req.Handle)
	if h == nil {
		return answer
	}
	switch req.Op {
	case domain.NetOpAccept:
		return d.netAccept(ctx, h, timeout)
	case opRead:
		return d.netRead(ctx, h, req.MaxBytes, timeout)
	case opWrite:
		return d.netWrite(ctx, h, req, timeout)
	case opTLSUpgrade:
		return d.netUpgrade(ctx, h, req.TLS, timeout)
	case opCloseWrite:
		return d.netCloseWrite(h)
	}
	end := domain.NetEndedClosed
	if h.eof {
		end = domain.NetEndedPeerClosed
	}
	if err := d.endHandle(ctx, h, end); err != nil {
		return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
	}
	return doorAnswer{ok: map[string]any{}}
}

func (d *doorCall) netTimeout(requested *int) (time.Duration, *domain.DoorError) {
	left := d.timer.Remaining()
	if requested == nil {
		return left, nil
	}
	if *requested < 0 || *requested > domain.MaxDoorNetTimeoutMS {
		return 0, &domain.DoorError{Code: domain.DoorBadRequest, Message: fmt.Sprintf("timeout_ms is %d; it must be 0 to %d", *requested, domain.MaxDoorNetTimeoutMS)}
	}
	if *requested == 0 {
		return immediateWait, nil
	}
	return min(time.Duration(*requested)*time.Millisecond, left), nil
}

func (d *doorCall) handleOf(id *int) (*netHandle, doorAnswer) {
	if id == nil {
		return nil, refused(domain.DoorBadRequest, "handle is needed")
	}
	i := slices.IndexFunc(d.sockets.open, func(h *netHandle) bool { return h.id == *id })
	if i < 0 {
		return nil, refused(domain.DoorBadRequest, "no open handle %d", *id)
	}
	return d.sockets.open[i], doorAnswer{}
}

func protocolOf(p *string) (string, *domain.DoorError) {
	if p == nil || (*p != domain.NetTCP && *p != domain.NetUDP) {
		return "", &domain.DoorError{Code: domain.DoorBadRequest, Message: "protocol must be tcp or udp"}
	}
	return *p, nil
}

func (d *doorCall) startHandle(ctx context.Context, use domain.DoorUse) (doorAnswer, bool) {
	if a, closed := d.closed(ctx, use.Door, use); closed {
		return a, false
	}
	if len(d.sockets.open) >= domain.MaxDoorNetHandles {
		use.Error, use.Message = domain.DoorLimit, fmt.Sprintf("this request already holds %d open handles", domain.MaxDoorNetHandles)
		return d.refuse(ctx, use), false
	}
	if a, over := d.operation(); over {
		return a, false
	}
	return doorAnswer{}, true
}

func (d *doorCall) keepHandle(h *netHandle) int {
	d.sockets.next++
	h.id = d.sockets.next
	h.use.Door = h.door
	d.sockets.open = append(d.sockets.open, h)
	return h.id
}

func (d *doorCall) netConnect(ctx context.Context, req netRequest, timeout time.Duration) doorAnswer {
	protocol, problem := protocolOf(req.Protocol)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if req.Host == nil || req.Port == nil {
		return refused(domain.DoorBadRequest, "host and port are needed")
	}
	if *req.Port < 1 || *req.Port > 65535 {
		return refused(domain.DoorBadRequest, "port is %d; it must be 1 to 65535", *req.Port)
	}
	if req.TLS != nil && protocol != domain.NetTCP {
		return refused(domain.DoorBadRequest, "tls works only over tcp")
	}
	host, err := normalizeHost(*req.Host)
	if err != nil {
		return refused(domain.DoorBadRequest, "%s", err.Error())
	}
	var config *tls.Config
	if req.TLS != nil {
		if config, problem = clientTLS(req.TLS, host); problem != nil {
			return doorAnswer{err: problem}
		}
	}
	use := domain.DoorUse{Door: permission.DoorNetConnect, Net: domain.DoorNet{Op: domain.NetOpConnect, Protocol: protocol, Host: host, Port: *req.Port}}
	a, ok := d.startHandle(ctx, use)
	if !ok {
		return a
	}
	grant, granted := hostGrant(host, d.ext.Doors, permission.DoorNetConnect)
	if !granted {
		use.Error, use.Message = domain.DoorDenied, "the host "+host+" isn't granted"
		d.record(ctx, use)
		return refused(use.Error, "%s", use.Message)
	}
	use.Grant = grant
	h := &netHandle{door: permission.DoorNetConnect, use: use, started: time.Now()}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(dialCtx, protocol, domain.HostPort(host, *req.Port))
	if err != nil {
		return d.openFailed(ctx, h, d.netFailure(ctx, dialCtx, err))
	}
	h.conn = conn
	h.use.Net.Local, h.use.Remote = conn.LocalAddr().String(), conn.RemoteAddr().String()
	if tcp, ok := conn.(*net.TCPConn); ok {
		h.tcp = tcp
	}
	opened := map[string]any{"protocol": protocol, "local": h.use.Net.Local, "remote": h.use.Remote}
	if config != nil {
		version, answer := d.handshake(ctx, h, tls.Client(conn, config), config.ServerName, timeout)
		if answer.err != nil {
			return d.openFailed(ctx, h, answer)
		}
		opened["tls"] = version
	}
	opened[fieldHandle] = d.keepHandle(h)
	return doorAnswer{ok: opened}
}

func (d *doorCall) openFailed(ctx context.Context, h *netHandle, answer doorAnswer) doorAnswer {
	h.use.Error, h.use.Message = answer.err.Code, answer.err.Message
	h.use.Net.Ended = domain.NetEndedError
	if answer.err.Code == domain.DoorTimedOut {
		h.use.Net.Ended = domain.NetEndedTimedOut
	}
	h.use.Duration = time.Since(h.started)
	if h.conn != nil {
		if err := h.conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			answer = refused(domain.DoorFailed, "%s; closing it failed: %s", answer.err.Message, firstLine(err.Error()))
		}
	}
	d.record(ctx, h.use)
	return answer
}

func pemField(name string, v *string) ([]byte, *domain.DoorError) {
	if v == nil {
		return nil, nil
	}
	if len(*v) > domain.MaxDoorNetPEM {
		return nil, &domain.DoorError{Code: domain.DoorTooLarge, Message: fmt.Sprintf("%s is %d bytes, over %d", name, len(*v), domain.MaxDoorNetPEM)}
	}
	return []byte(*v), nil
}

func alpnOf(t *netTLS) ([]string, *domain.DoorError) {
	if t.ALPN == nil {
		return nil, nil
	}
	if len(*t.ALPN) > domain.MaxDoorNetALPN {
		return nil, &domain.DoorError{Code: domain.DoorBadRequest, Message: fmt.Sprintf("alpn names %d protocols; at most %d", len(*t.ALPN), domain.MaxDoorNetALPN)}
	}
	return *t.ALPN, nil
}

func clientTLS(t *netTLS, host string) (*tls.Config, *domain.DoorError) {
	if t.CertificatePEM != nil || t.KeyPEM != nil {
		return nil, &domain.DoorError{Code: domain.DoorBadRequest, Message: "certificate_pem and key_pem are for a listener"}
	}
	alpn, problem := alpnOf(t)
	if problem != nil {
		return nil, problem
	}
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, NextProtos: alpn}
	if t.ServerName != nil {
		config.ServerName = *t.ServerName
	}
	ca, problem := pemField("ca_pem", t.CAPEM)
	if problem != nil {
		return nil, problem
	}
	if ca != nil {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, &domain.DoorError{Code: domain.DoorFailed, Message: "ca_pem holds no certificate that parses"}
		}
		config.RootCAs = pool
	}
	return config, nil
}

func serverTLS(t *netTLS) (*tls.Config, *domain.DoorError) {
	if t.ServerName != nil || t.CAPEM != nil {
		return nil, &domain.DoorError{Code: domain.DoorBadRequest, Message: "server_name and ca_pem are for a connection"}
	}
	cert, problem := pemField("certificate_pem", t.CertificatePEM)
	if problem != nil {
		return nil, problem
	}
	key, problem := pemField("key_pem", t.KeyPEM)
	if problem != nil {
		return nil, problem
	}
	if cert == nil || key == nil {
		return nil, &domain.DoorError{Code: domain.DoorBadRequest, Message: "a tls listener needs certificate_pem and key_pem"}
	}
	alpn, problem := alpnOf(t)
	if problem != nil {
		return nil, problem
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, &domain.DoorError{Code: domain.DoorFailed, Message: firstLine(err.Error())}
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12, NextProtos: alpn}, nil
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

func (d *doorCall) handshake(ctx context.Context, h *netHandle, conn *tls.Conn, verifiedName string, timeout time.Duration) (map[string]any, doorAnswer) {
	hsCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := conn.HandshakeContext(hsCtx); err != nil {
		return nil, d.netFailure(ctx, hsCtx, err)
	}
	state := conn.ConnectionState()
	name := verifiedName
	if name == "" {
		name = state.ServerName
	}
	h.tls, h.conn = conn, conn
	h.use.Net.TLSVersion, h.use.Net.ServerName = tlsVersion(state.Version), name
	return map[string]any{"version": h.use.Net.TLSVersion, "server_name": name, "alpn": state.NegotiatedProtocol}, doorAnswer{}
}

func (d *doorCall) netFailure(ctx, opCtx context.Context, err error) doorAnswer {
	var timeout net.Error
	switch {
	case ctx.Err() != nil && d.timer.TimedOut():
		return refused(domain.DoorTimedOut, "the request's time ran out")
	case ctx.Err() != nil:
		return refused(domain.DoorCancelled, "cancelled")
	case opCtx != nil && opCtx.Err() != nil, errors.As(err, &timeout) && timeout.Timeout():
		return refused(domain.DoorTimedOut, "no answer within the timeout")
	}
	return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
}

func (d *doorCall) netListen(ctx context.Context, req netRequest) doorAnswer {
	protocol, problem := protocolOf(req.Protocol)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if req.Address == nil || req.Port == nil {
		return refused(domain.DoorBadRequest, "address and port are needed")
	}
	if *req.Port < 0 || *req.Port > 65535 {
		return refused(domain.DoorBadRequest, "port is %d; it must be 0 to 65535", *req.Port)
	}
	addr, err := netip.ParseAddr(*req.Address)
	if err != nil || addr.Zone() != "" {
		return refused(domain.DoorBadRequest, "address must be a literal IP address without a zone")
	}
	address := addressHost(addr)
	var config *tls.Config
	if req.TLS != nil {
		if protocol != domain.NetTCP {
			return refused(domain.DoorBadRequest, "tls works only over tcp")
		}
		if config, problem = serverTLS(req.TLS); problem != nil {
			return doorAnswer{err: problem}
		}
	}
	use := domain.DoorUse{Door: permission.DoorNetListen, Net: domain.DoorNet{Op: domain.NetOpListen, Protocol: protocol, Host: address, Port: *req.Port}}
	a, ok := d.startHandle(ctx, use)
	if !ok {
		return a
	}
	grant := slices.IndexFunc(d.ext.Doors, func(g permission.Door) bool {
		return g.Kind == permission.DoorNetListen && (g.Target == permission.AnyTarget || g.Target == address)
	})
	if grant < 0 {
		use.Error, use.Message = domain.DoorDenied, "the address "+address+" isn't granted"
		d.record(ctx, use)
		return refused(use.Error, "%s", use.Message)
	}
	use.Grant = d.ext.Doors[grant].String()
	h := &netHandle{door: permission.DoorNetListen, use: use, started: time.Now(), serveTLS: config}
	bind := domain.HostPort(address, *req.Port)
	var lc net.ListenConfig
	if protocol == domain.NetTCP {
		l, err := lc.Listen(ctx, domain.NetTCP, bind)
		if err != nil {
			return d.openFailed(ctx, h, d.netFailure(ctx, nil, err))
		}
		h.listener, ok = l.(*net.TCPListener)
		if !ok {
			return d.openFailed(ctx, h, refused(domain.DoorFailed, "the listener isn't TCP"))
		}
		h.use.Net.Local = l.Addr().String()
	} else {
		pc, err := lc.ListenPacket(ctx, domain.NetUDP, bind)
		if err != nil {
			return d.openFailed(ctx, h, d.netFailure(ctx, nil, err))
		}
		h.packets, ok = pc.(*net.UDPConn)
		if !ok {
			return d.openFailed(ctx, h, refused(domain.DoorFailed, "the socket isn't UDP"))
		}
		h.peers = map[netip.AddrPort]bool{}
		h.use.Net.Local = pc.LocalAddr().String()
	}
	return doorAnswer{ok: map[string]any{fieldHandle: d.keepHandle(h), "protocol": protocol, "local": h.use.Net.Local}}
}

func (d *doorCall) netAccept(ctx context.Context, l *netHandle, timeout time.Duration) doorAnswer {
	if l.listener == nil {
		return refused(domain.DoorBadRequest, "handle %d isn't a tcp listener", l.id)
	}
	use := domain.DoorUse{Door: permission.DoorNetListen, Grant: l.use.Grant, Net: domain.DoorNet{Op: domain.NetOpAccept, Protocol: domain.NetTCP, Host: l.use.Net.Host, Port: l.use.Net.Port}}
	a, ok := d.startHandle(ctx, use)
	if !ok {
		return a
	}
	deadline := time.Now().Add(timeout)
	done, err := waitOn(ctx, l.listener.SetDeadline, timeout)
	if err != nil {
		return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
	}
	conn, err := l.listener.AcceptTCP()
	if err = errors.Join(err, done()); err != nil {
		if conn != nil {
			err = errors.Join(err, conn.Close())
		}
		return d.netFailure(ctx, nil, err)
	}
	l.use.Net.Connections++
	h := &netHandle{door: permission.DoorNetListen, use: use, started: time.Now(), conn: conn, tcp: conn, parent: l}
	h.use.Net.Local, h.use.Remote = conn.LocalAddr().String(), conn.RemoteAddr().String()
	answer := map[string]any{"local": h.use.Net.Local, "remote": h.use.Remote}
	if l.serveTLS != nil {
		version, failed := d.handshake(ctx, h, tls.Server(conn, l.serveTLS), "", time.Until(deadline))
		if failed.err != nil {
			return d.openFailed(ctx, h, failed)
		}
		answer["tls"] = version
	}
	answer[fieldHandle] = d.keepHandle(h)
	return doorAnswer{ok: answer}
}

func waitOn(ctx context.Context, set func(time.Time) error, timeout time.Duration) (func() error, error) {
	if err := set(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	var stopErr error
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		stopErr = set(time.Now())
	})
	return func() error {
		if !stop() {
			<-stopped
			return stopErr
		}
		return nil
	}, nil
}

func (d *doorCall) netRead(ctx context.Context, h *netHandle, maxBytes *int, timeout time.Duration) doorAnswer {
	if h.listener != nil {
		return refused(domain.DoorBadRequest, "handle %d is a tcp listener; accept from it", h.id)
	}
	if maxBytes == nil || *maxBytes < 1 || *maxBytes > domain.MaxDoorNetData {
		return refused(domain.DoorBadRequest, "max_bytes must be 1 to %d", domain.MaxDoorNetData)
	}
	if h.packets != nil {
		return d.netReadFrom(ctx, h, *maxBytes, timeout)
	}
	done, err := waitOn(ctx, h.conn.SetReadDeadline, timeout)
	if err != nil {
		return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
	}
	size := *maxBytes
	if h.use.Net.Protocol == domain.NetUDP {
		size = maxUDPDatagram
	}
	buf := make([]byte, size)
	n, err := h.conn.Read(buf)
	err = errors.Join(err, done())
	if h.use.Net.Protocol == domain.NetUDP {
		if err != nil {
			return d.netFailure(ctx, nil, err)
		}
		h.use.Net.DatagramsReceived++
		h.use.ReceivedBytes += int64(n)
		return doorAnswer{ok: map[string]any{"data_base64": base64.StdEncoding.EncodeToString(buf[:min(n, *maxBytes)]), "truncated": n > *maxBytes}}
	}
	h.use.ReceivedBytes += int64(n)
	switch {
	case n > 0:
		return doorAnswer{ok: map[string]any{"data_base64": base64.StdEncoding.EncodeToString(buf[:n]), "eof": false}}
	case errors.Is(err, io.EOF):
		h.eof = true
		return doorAnswer{ok: map[string]any{"data_base64": "", "eof": true}}
	case err != nil:
		return d.netFailure(ctx, nil, err)
	}
	return doorAnswer{ok: map[string]any{"data_base64": "", "eof": false}}
}

func (d *doorCall) netReadFrom(ctx context.Context, h *netHandle, maxBytes int, timeout time.Duration) doorAnswer {
	done, err := waitOn(ctx, h.packets.SetReadDeadline, timeout)
	if err != nil {
		return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
	}
	buf := make([]byte, maxUDPDatagram)
	n, from, err := h.packets.ReadFromUDPAddrPort(buf)
	err = errors.Join(err, done())
	if err != nil {
		return d.netFailure(ctx, nil, err)
	}
	from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
	h.peers[from] = true
	h.use.Net.DatagramsReceived++
	h.use.ReceivedBytes += int64(n)
	return doorAnswer{ok: map[string]any{"data_base64": base64.StdEncoding.EncodeToString(buf[:min(n, maxBytes)]), "truncated": n > maxBytes, "from": from.String()}}
}

func (d *doorCall) netWrite(ctx context.Context, h *netHandle, req netRequest, timeout time.Duration) doorAnswer {
	if h.listener != nil {
		return refused(domain.DoorBadRequest, "handle %d is a tcp listener; accept from it", h.id)
	}
	if req.DataBase64 == nil {
		return refused(domain.DoorBadRequest, "data_base64 is needed")
	}
	if base64.StdEncoding.DecodedLen(len(*req.DataBase64)) > domain.MaxDoorNetData+2 {
		return refused(domain.DoorTooLarge, "the data is over %d bytes", domain.MaxDoorNetData)
	}
	data, err := base64.StdEncoding.DecodeString(*req.DataBase64)
	if err != nil {
		return refused(domain.DoorBadRequest, "data_base64 isn't base64: %s", err.Error())
	}
	if len(data) > domain.MaxDoorNetData {
		return refused(domain.DoorTooLarge, "the data is %d bytes, over %d", len(data), domain.MaxDoorNetData)
	}
	udp := h.use.Net.Protocol == domain.NetUDP
	if udp && len(data) > domain.MaxDoorNetDatagram {
		return refused(domain.DoorTooLarge, "a datagram is at most %d bytes; this one is %d", domain.MaxDoorNetDatagram, len(data))
	}
	if (req.To != nil) != (h.packets != nil) {
		return refused(domain.DoorBadRequest, "to is needed on a listening udp socket and only there")
	}
	if h.packets != nil {
		return d.netWriteTo(ctx, h, *req.To, data, timeout)
	}
	done, err := waitOn(ctx, h.conn.SetWriteDeadline, timeout)
	if err != nil {
		return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
	}
	n, err := h.conn.Write(data)
	err = errors.Join(err, done())
	h.use.SentBytes += int64(n)
	if err != nil {
		return d.failClose(ctx, h, d.netFailure(ctx, nil, err))
	}
	if udp {
		h.use.Net.DatagramsSent++
	}
	return doorAnswer{ok: map[string]any{"bytes": n}}
}

func (d *doorCall) netWriteTo(ctx context.Context, h *netHandle, to string, data []byte, timeout time.Duration) doorAnswer {
	target, err := netip.ParseAddrPort(to)
	if err != nil {
		return refused(domain.DoorBadRequest, "to must be ip:port: %s", firstLine(err.Error()))
	}
	target = netip.AddrPortFrom(target.Addr().Unmap(), target.Port())
	if !h.peers[target] && !hostGranted(addressHost(target.Addr()), d.ext.Doors, permission.DoorNetConnect) {
		use := domain.DoorUse{Door: permission.DoorNetListen, Error: domain.DoorDenied, Message: "the address " + target.String() + " sent nothing to this socket and isn't granted",
			Net: domain.DoorNet{Op: h.use.Net.Op, Protocol: domain.NetUDP, Host: addressHost(target.Addr()), Port: int(target.Port())}}
		return d.refuse(ctx, use)
	}
	done, err := waitOn(ctx, h.packets.SetWriteDeadline, timeout)
	if err != nil {
		return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
	}
	n, err := h.packets.WriteToUDPAddrPort(data, target)
	err = errors.Join(err, done())
	if err != nil {
		return d.netFailure(ctx, nil, err)
	}
	h.use.SentBytes += int64(n)
	h.use.Net.DatagramsSent++
	return doorAnswer{ok: map[string]any{"bytes": n}}
}

func (d *doorCall) failClose(ctx context.Context, h *netHandle, answer doorAnswer) doorAnswer {
	h.use.Error, h.use.Message = answer.err.Code, answer.err.Message
	end := domain.NetEndedError
	if answer.err.Code == domain.DoorTimedOut {
		end = domain.NetEndedTimedOut
	}
	if err := d.endHandle(ctx, h, end); err != nil {
		return refused(answer.err.Code, "%s; closing it failed: %s", answer.err.Message, firstLine(err.Error()))
	}
	return answer
}

func (d *doorCall) netUpgrade(ctx context.Context, h *netHandle, t *netTLS, timeout time.Duration) doorAnswer {
	switch {
	case h.door != permission.DoorNetConnect || h.tcp == nil:
		return refused(domain.DoorBadRequest, "handle %d isn't a tcp connection made by connect", h.id)
	case h.tls != nil:
		return refused(domain.DoorBadRequest, "handle %d already uses TLS", h.id)
	case t == nil:
		return refused(domain.DoorBadRequest, "tls is needed")
	}
	config, problem := clientTLS(t, h.use.Net.Host)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if a, closed := d.closed(ctx, permission.DoorNetConnect, domain.DoorUse{Door: permission.DoorNetConnect, Net: h.use.Net}); closed {
		return a
	}
	version, answer := d.handshake(ctx, h, tls.Client(h.tcp, config), config.ServerName, timeout)
	if answer.err != nil {
		return d.failClose(ctx, h, answer)
	}
	return doorAnswer{ok: map[string]any{"tls": version}}
}

func (d *doorCall) netCloseWrite(h *netHandle) doorAnswer {
	if h.tcp == nil {
		return refused(domain.DoorBadRequest, "handle %d isn't a tcp connection", h.id)
	}
	var err error
	if h.tls != nil {
		err = h.tls.CloseWrite()
	}
	if err == nil {
		err = h.tcp.CloseWrite()
	}
	if err != nil {
		return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
	}
	return doorAnswer{ok: map[string]any{}}
}

func (h *netHandle) close() error {
	switch {
	case h.listener != nil:
		return h.listener.Close()
	case h.packets != nil:
		return h.packets.Close()
	case h.tls != nil:
		if err := h.tcp.SetWriteDeadline(time.Now().Add(tlsCloseWait)); err != nil {
			return errors.Join(err, h.tcp.Close())
		}
		return h.tls.Close()
	}
	return h.conn.Close()
}

func (d *doorCall) endHandle(ctx context.Context, h *netHandle, end string) error {
	d.sockets.open = slices.DeleteFunc(d.sockets.open, func(o *netHandle) bool { return o == h })
	err := h.close()
	if err != nil && h.use.Error == "" {
		h.use.Error, h.use.Message = domain.DoorFailed, "closing it failed: "+firstLine(err.Error())
		end = domain.NetEndedError
	}
	h.use.Net.Ended = end
	h.use.Duration = time.Since(h.started)
	d.record(ctx, h.use)
	return err
}

func (d *doorCall) closeSockets(ctx context.Context) {
	if d == nil {
		return
	}
	listenersFirst := slices.Clone(d.sockets.open)
	slices.SortStableFunc(listenersFirst, func(a, b *netHandle) int {
		switch {
		case a.isListener() == b.isListener():
			return 0
		case a.isListener():
			return -1
		}
		return 1
	})
	for _, h := range listenersFirst {
		if err := d.endHandle(ctx, h, domain.NetEndedRequestEnd); err != nil {
			d.keepFatal(fmt.Errorf("closing %s's handle %d at the end of its request: %w", d.ext.Name, h.id, err))
		}
	}
}
