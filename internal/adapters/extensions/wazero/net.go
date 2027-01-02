package wazero

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/extensions/network"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxUDPDatagram  = 1 << 16
	maxUDPPayload   = 65507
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
	conn     *network.Conn
	packets  *network.Packets
	listener *network.Listener
	permit   domain.ListenPermit
	serveTLS *network.ServerTLS
	eof      bool
}

func (h *netHandle) isListener() bool { return h.listener != nil || h.packets != nil }

func (h *netHandle) isTCP() bool { return h.conn != nil && h.use.Net.Protocol == domain.NetTCP }

type netHandles struct {
	next int
	open []*netHandle
}

func (d *doorCall) net(ctx context.Context, data []byte) doorAnswer {
	var req netRequest
	if problem := decodeOp(data, &req, &req.Op, netFields, "op must be connect, listen, accept, read, write, tls_upgrade, close_write or close"); problem != nil {
		return doorAnswer{err: problem}
	}
	timeout, problem := domain.SocketTimeout(req.TimeoutMS, d.timer.Remaining())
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

func (r netRequest) socket(host *string) domain.SocketAsk {
	ask := domain.SocketAsk{Host: host, Port: r.Port, TLS: r.TLS != nil}
	if r.Protocol != nil {
		ask.Protocol = *r.Protocol
	}
	return ask
}

func (d *doorCall) keepHandle(h *netHandle) int {
	d.sockets.next++
	h.id = d.sockets.next
	h.use.Door = h.door
	d.sockets.open = append(d.sockets.open, h)
	return h.id
}

func (d *doorCall) netConnect(ctx context.Context, req netRequest, timeout time.Duration) doorAnswer {
	target, problem := req.socket(req.Host).Connect()
	if problem != nil {
		return doorAnswer{err: problem}
	}
	use := domain.DoorUse{Door: permission.DoorNetConnect, Net: target.Net()}
	var config *network.ClientTLS
	if req.TLS != nil {
		if config, problem = clientTLS(req.TLS, use.Net.Host); problem != nil {
			return d.refusal(ctx, use, d.request.Refuse(*problem))
		}
	}
	permit, refusal := d.request.Connect(target)
	if refusal != nil {
		return d.refusal(ctx, use, refusal)
	}
	access, err := permit.Access()
	if err != nil {
		return refused(domain.DoorFailed, "%s", err.Error())
	}
	use.Grant = access.Grant
	h := &netHandle{door: permission.DoorNetConnect, use: use, started: time.Now()}
	if h.conn, err = network.Connect(ctx, permit, timeout); err != nil {
		return d.openFailed(ctx, h, d.netFailure(ctx, err))
	}
	h.use.Net.Local, h.use.Remote = h.conn.Local(), h.conn.Remote()
	opened := map[string]any{"protocol": use.Net.Protocol, "local": h.use.Net.Local, "remote": h.use.Remote}
	if config != nil {
		state, err := h.conn.StartClientTLS(ctx, config, timeout)
		if err != nil {
			return d.openFailed(ctx, h, d.netFailure(ctx, err))
		}
		opened["tls"] = h.secured(state)
	}
	opened[fieldHandle] = d.keepHandle(h)
	return doorAnswer{ok: opened}
}

func (h *netHandle) secured(state network.TLSState) map[string]any {
	h.use.Net.TLSVersion, h.use.Net.ServerName = state.Version, state.ServerName
	return map[string]any{"version": state.Version, "server_name": state.ServerName, "alpn": state.ALPN}
}

func (d *doorCall) openFailed(ctx context.Context, h *netHandle, answer doorAnswer) doorAnswer {
	h.use.Error, h.use.Message = answer.err.Code, answer.err.Message
	h.use.Net.Ended = domain.NetEndedError
	if answer.err.Code == domain.DoorTimedOut {
		h.use.Net.Ended = domain.NetEndedTimedOut
	}
	h.use.Duration = time.Since(h.started)
	if h.conn != nil {
		if err := h.conn.Close(); err != nil && !network.AlreadyClosed(err) {
			answer = refused(domain.DoorFailed, "%s; closing it failed: %s", answer.err.Message, firstLine(err.Error()))
		}
	}
	d.record(ctx, h.use)
	return answer
}

func pemBytes(pem *string) []byte {
	if pem == nil {
		return nil
	}
	return []byte(*pem)
}

func (t *netTLS) protocols() []string {
	if t.ALPN == nil {
		return nil
	}
	return *t.ALPN
}

func clientTLS(t *netTLS, host string) (*network.ClientTLS, *domain.DoorError) {
	if problem := domain.SocketTLS(*t).Client(); problem != nil {
		return nil, problem
	}
	name := host
	if t.ServerName != nil {
		name = *t.ServerName
	}
	config, err := network.NewClientTLS(name, pemBytes(t.CAPEM), t.protocols())
	if err != nil {
		return nil, &domain.DoorError{Code: domain.DoorFailed, Message: firstLine(err.Error())}
	}
	return config, nil
}

func serverTLS(t *netTLS) (*network.ServerTLS, *domain.DoorError) {
	if problem := domain.SocketTLS(*t).Server(); problem != nil {
		return nil, problem
	}
	config, err := network.NewServerTLS(pemBytes(t.CertificatePEM), pemBytes(t.KeyPEM), t.protocols())
	if err != nil {
		return nil, &domain.DoorError{Code: domain.DoorFailed, Message: firstLine(err.Error())}
	}
	return config, nil
}

func (d *doorCall) netFailure(ctx context.Context, err error) doorAnswer {
	switch {
	case ctx.Err() != nil && d.timer.TimedOut():
		return refused(domain.DoorTimedOut, "the request's time ran out")
	case ctx.Err() != nil:
		return refused(domain.DoorCancelled, "cancelled")
	case network.TimedOut(err):
		return refused(domain.DoorTimedOut, "no answer within the timeout")
	}
	return refused(domain.DoorFailed, "%s", firstLine(err.Error()))
}

func (d *doorCall) netListen(ctx context.Context, req netRequest) doorAnswer {
	target, problem := req.socket(req.Address).Listen()
	if problem != nil {
		return doorAnswer{err: problem}
	}
	use := domain.DoorUse{Door: permission.DoorNetListen, Net: target.Net()}
	var config *network.ServerTLS
	if req.TLS != nil {
		if config, problem = serverTLS(req.TLS); problem != nil {
			return d.refusal(ctx, use, d.request.Refuse(*problem))
		}
	}
	permit, refusal := d.request.Listen(target)
	if refusal != nil {
		return d.refusal(ctx, use, refusal)
	}
	access, err := permit.Access()
	if err != nil {
		return refused(domain.DoorFailed, "%s", err.Error())
	}
	use.Grant = access.Grant
	h := &netHandle{door: permission.DoorNetListen, use: use, started: time.Now(), permit: permit, serveTLS: config}
	if use.Net.Protocol == domain.NetTCP {
		if h.listener, err = network.Listen(ctx, permit); err != nil {
			return d.openFailed(ctx, h, d.netFailure(ctx, err))
		}
		h.use.Net.Local = h.listener.Local()
	} else {
		if h.packets, err = network.ListenPackets(ctx, permit); err != nil {
			return d.openFailed(ctx, h, d.netFailure(ctx, err))
		}
		h.use.Net.Local = h.packets.Local()
	}
	return doorAnswer{ok: map[string]any{fieldHandle: d.keepHandle(h), "protocol": use.Net.Protocol, "local": h.use.Net.Local}}
}

func (d *doorCall) netAccept(ctx context.Context, l *netHandle, timeout time.Duration) doorAnswer {
	if l.listener == nil {
		return refused(domain.DoorBadRequest, "handle %d isn't a tcp listener", l.id)
	}
	use := domain.DoorUse{Door: permission.DoorNetListen, Grant: l.use.Grant, Net: domain.DoorNet{Op: domain.NetOpAccept, Protocol: domain.NetTCP, Host: l.use.Net.Host, Port: l.use.Net.Port}}
	permit, refusal := d.request.Accept(l.permit)
	if refusal != nil {
		return d.refusal(ctx, use, refusal)
	}
	deadline := time.Now().Add(timeout)
	conn, err := l.listener.Accept(ctx, permit, timeout)
	if err != nil {
		return d.netFailure(ctx, err)
	}
	l.use.Net.Connections++
	h := &netHandle{door: permission.DoorNetListen, use: use, started: time.Now(), conn: conn}
	h.use.Net.Local, h.use.Remote = conn.Local(), conn.Remote()
	answer := map[string]any{"local": h.use.Net.Local, "remote": h.use.Remote}
	if l.serveTLS != nil {
		state, err := conn.StartServerTLS(ctx, l.serveTLS, time.Until(deadline))
		if err != nil {
			return d.openFailed(ctx, h, d.netFailure(ctx, err))
		}
		answer["tls"] = h.secured(state)
	}
	answer[fieldHandle] = d.keepHandle(h)
	return doorAnswer{ok: answer}
}

func (d *doorCall) netRead(ctx context.Context, h *netHandle, maxBytes *int, timeout time.Duration) doorAnswer {
	if h.listener != nil {
		return refused(domain.DoorBadRequest, "handle %d is a tcp listener; accept from it", h.id)
	}
	most, problem := domain.SocketRead(maxBytes)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	if h.packets != nil {
		return d.netReadFrom(ctx, h, most, timeout)
	}
	size := most
	if h.use.Net.Protocol == domain.NetUDP {
		size = maxUDPDatagram
	}
	buf := make([]byte, size)
	n, err := h.conn.Read(ctx, buf, timeout)
	if h.use.Net.Protocol == domain.NetUDP {
		if err != nil {
			return d.netFailure(ctx, err)
		}
		h.use.Net.DatagramsReceived++
		h.use.ReceivedBytes += int64(n)
		return doorAnswer{ok: map[string]any{"data_base64": base64.StdEncoding.EncodeToString(buf[:min(n, most)]), "truncated": n > most}}
	}
	h.use.ReceivedBytes += int64(n)
	switch {
	case n > 0:
		return doorAnswer{ok: map[string]any{"data_base64": base64.StdEncoding.EncodeToString(buf[:n]), "eof": false}}
	case errors.Is(err, io.EOF):
		h.eof = true
		return doorAnswer{ok: map[string]any{"data_base64": "", "eof": true}}
	case err != nil:
		return d.netFailure(ctx, err)
	}
	return doorAnswer{ok: map[string]any{"data_base64": "", "eof": false}}
}

func (d *doorCall) netReadFrom(ctx context.Context, h *netHandle, maxBytes int, timeout time.Duration) doorAnswer {
	buf := make([]byte, maxUDPDatagram)
	n, from, err := h.packets.Read(ctx, buf, timeout)
	if err != nil {
		return d.netFailure(ctx, err)
	}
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
	data, problem := decoded(fieldDataBase64, *req.DataBase64, domain.DoorPartSocketData)
	if problem != nil {
		return doorAnswer{err: problem}
	}
	udp := h.use.Net.Protocol == domain.NetUDP
	if udp && len(data) > maxUDPPayload {
		return refused(domain.DoorTooLarge, "a datagram is at most %d bytes; this one is %d", maxUDPPayload, len(data))
	}
	if (req.To != nil) != (h.packets != nil) {
		return refused(domain.DoorBadRequest, "to is needed on a listening udp socket and only there")
	}
	if h.packets != nil {
		return d.netWriteTo(ctx, h, *req.To, data, timeout)
	}
	n, err := h.conn.Write(ctx, data, timeout)
	h.use.SentBytes += int64(n)
	if err != nil {
		return d.failClose(ctx, h, d.netFailure(ctx, err))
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
	permit, refusal := d.request.Reply(h.permit, target)
	if refusal != nil {
		use := domain.DoorUse{Door: permission.DoorNetListen, Net: domain.ReplyTarget(target)}
		use.Net.Op = h.use.Net.Op
		return d.refusal(ctx, use, refusal)
	}
	n, err := h.packets.Reply(ctx, permit, data, timeout)
	if err != nil {
		return d.netFailure(ctx, err)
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
	case h.door != permission.DoorNetConnect || !h.isTCP():
		return refused(domain.DoorBadRequest, "handle %d isn't a tcp connection made by connect", h.id)
	case h.conn.Secure():
		return refused(domain.DoorBadRequest, "handle %d already uses TLS", h.id)
	case t == nil:
		return refused(domain.DoorBadRequest, "tls is needed")
	}
	config, problem := clientTLS(t, h.use.Net.Host)
	if problem != nil {
		return d.refusal(ctx, domain.DoorUse{Door: h.door, Net: h.use.Net}, d.request.Refuse(*problem))
	}
	state, err := h.conn.StartClientTLS(ctx, config, timeout)
	if err != nil {
		return d.failClose(ctx, h, d.netFailure(ctx, err))
	}
	return doorAnswer{ok: map[string]any{"tls": h.secured(state)}}
}

func (d *doorCall) netCloseWrite(h *netHandle) doorAnswer {
	if !h.isTCP() {
		return refused(domain.DoorBadRequest, "handle %d isn't a tcp connection", h.id)
	}
	if err := h.conn.CloseWrite(); err != nil {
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
