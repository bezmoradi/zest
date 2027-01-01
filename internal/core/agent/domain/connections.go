package domain

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const lastPort = 65535

var errEmptyPermit = errors.New("the permit is empty, so nothing allowed this connection")

type SocketAsk struct {
	Protocol string
	Host     *string
	Port     *int
	TLS      bool
}

type ConnectTarget struct{ net DoorNet }

type ListenTarget struct{ net DoorNet }

func (t ConnectTarget) Net() DoorNet { return t.net }

func (t ListenTarget) Net() DoorNet { return t.net }

func (a SocketAsk) problem(hostField string, firstPort int) *DoorError {
	switch {
	case a.Protocol != NetTCP && a.Protocol != NetUDP:
		return badRequest("protocol must be tcp or udp")
	case a.Host == nil || a.Port == nil:
		return badRequest("%s and port are needed", hostField)
	case *a.Port < firstPort || *a.Port > lastPort:
		return badRequest("port is %d; it must be %d to %d", *a.Port, firstPort, lastPort)
	}
	return nil
}

func (a SocketAsk) tlsProblem() *DoorError {
	if a.TLS && a.Protocol != NetTCP {
		return badRequest("tls works only over tcp")
	}
	return nil
}

func (a SocketAsk) Connect() (ConnectTarget, *DoorError) {
	if problem := a.problem("host", 1); problem != nil {
		return ConnectTarget{}, problem
	}
	if problem := a.tlsProblem(); problem != nil {
		return ConnectTarget{}, problem
	}
	host, err := normalHost(*a.Host)
	if err != nil {
		return ConnectTarget{}, badRequest("%s", err.Error())
	}
	return ConnectTarget{net: DoorNet{Op: NetOpConnect, Protocol: a.Protocol, Host: host, Port: *a.Port}}, nil
}

func (a SocketAsk) Listen() (ListenTarget, *DoorError) {
	if problem := a.problem("address", 0); problem != nil {
		return ListenTarget{}, problem
	}
	addr, err := netip.ParseAddr(*a.Host)
	if err != nil || addr.Zone() != "" {
		return ListenTarget{}, badRequest("address must be a literal IP address without a zone")
	}
	if problem := a.tlsProblem(); problem != nil {
		return ListenTarget{}, problem
	}
	return ListenTarget{net: DoorNet{Op: NetOpListen, Protocol: a.Protocol, Host: addressText(addr), Port: *a.Port}}, nil
}

func normalHost(host string) (string, error) {
	for _, r := range host {
		if r >= 0x80 {
			return "", errors.New("a host name with a non-ASCII character; use its xn-- form")
		}
	}
	if strings.Contains(host, "%") {
		return "", errors.New("an IPv6 address with a zone")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return "", errors.New("an empty host")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addressText(addr), nil
	}
	return host, nil
}

func addressText(addr netip.Addr) string {
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return "[" + addr.String() + "]"
}

func (e ActiveExtension) grantFor(kind permission.DoorKind, host string) (string, bool) {
	i := slices.IndexFunc(e.Doors, func(d permission.Door) bool {
		subdomains, wildcard := strings.CutPrefix(d.Target, "*.")
		switch {
		case d.Kind != kind || host == "":
			return false
		case d.Target == permission.AnyTarget:
			return true
		case wildcard:
			return strings.HasSuffix(host, "."+subdomains)
		}
		return d.Target == host
	})
	if i < 0 {
		return "", false
	}
	return e.Doors[i].String(), true
}

type SocketAccess struct {
	Protocol string
	Host     string
	Port     int
	Grant    string
}

type heldSocket struct {
	request *DoorRequest
	access  SocketAccess
	opened  bool
	ended   bool
	senders map[netip.AddrPort]bool
}

func (s *heldSocket) allowed() (SocketAccess, error) {
	if s == nil || s.access.Host == "" {
		return SocketAccess{}, errEmptyPermit
	}
	if s.ended {
		return SocketAccess{}, errors.New("the permit has ended")
	}
	return s.access, nil
}

func (s *heldSocket) open() (SocketAccess, error) {
	access, err := s.allowed()
	if err != nil {
		return SocketAccess{}, err
	}
	if s.opened {
		return SocketAccess{}, errors.New("the permit was already used")
	}
	s.opened = true
	return access, nil
}

func (s *heldSocket) end() {
	if s != nil && !s.ended {
		s.ended = true
		s.request.sockets--
	}
}

type ConnectPermit struct{ socket *heldSocket }

type ListenPermit struct{ socket *heldSocket }

type AcceptPermit struct{ listening, socket *heldSocket }

type ReplyPermit struct {
	listening *heldSocket
	to        netip.AddrPort
}

func (p ConnectPermit) Access() (SocketAccess, error) { return p.socket.allowed() }

func (p ConnectPermit) Open() (SocketAccess, error) { return p.socket.open() }

func (p ConnectPermit) End() { p.socket.end() }

func (p ListenPermit) Access() (SocketAccess, error) { return p.socket.allowed() }

func (p ListenPermit) Open() (SocketAccess, error) { return p.socket.open() }

func (p ListenPermit) End() { p.socket.end() }

func (p ListenPermit) Heard(from netip.AddrPort) (netip.AddrPort, error) {
	if _, err := p.socket.allowed(); err != nil {
		return netip.AddrPort{}, err
	}
	from = unmapped(from)
	if len(p.socket.senders) < MaxDoorNetPeers {
		p.socket.senders[from] = true
	}
	return from, nil
}

func (p AcceptPermit) OpenFrom(listening ListenPermit) error {
	if _, err := p.socket.allowed(); err != nil {
		return err
	}
	if p.listening != listening.socket {
		return errors.New("the permit is for another listener")
	}
	_, err := p.socket.open()
	return err
}

func (p AcceptPermit) End() { p.socket.end() }

func (p ReplyPermit) Address(from ListenPermit) (netip.AddrPort, error) {
	if _, err := p.listening.allowed(); err != nil {
		return netip.AddrPort{}, err
	}
	if p.listening != from.socket {
		return netip.AddrPort{}, errors.New("the permit is for another socket")
	}
	return p.to, nil
}

func unmapped(a netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
}

func (r *DoorRequest) open(door permission.DoorKind, access SocketAccess, granted bool, notGranted string) (*heldSocket, *DoorRefusal) {
	if closed := r.Closed(door); closed != nil {
		return nil, closed
	}
	if r.sockets >= MaxDoorNetHandles {
		return nil, r.Refuse(DoorError{Code: DoorLimit, Message: fmt.Sprintf("this request already holds %d open handles", MaxDoorNetHandles)})
	}
	if !granted {
		return nil, r.Refuse(DoorError{Code: DoorDenied, Message: notGranted})
	}
	if over := r.Operation(); over != nil {
		return nil, over
	}
	r.sockets++
	return &heldSocket{request: r, access: access, senders: map[netip.AddrPort]bool{}}, nil
}

func (r *DoorRequest) Connect(target ConnectTarget) (ConnectPermit, *DoorRefusal) {
	to := target.net
	grant, granted := r.extension.grantFor(permission.DoorNetConnect, to.Host)
	socket, refusal := r.open(permission.DoorNetConnect, SocketAccess{Protocol: to.Protocol, Host: to.Host, Port: to.Port, Grant: grant}, granted, hostNotGranted(to.Host))
	return ConnectPermit{socket: socket}, refusal
}

func (r *DoorRequest) Listen(target ListenTarget) (ListenPermit, *DoorRefusal) {
	on := target.net
	grant, granted := r.extension.grantFor(permission.DoorNetListen, on.Host)
	socket, refusal := r.open(permission.DoorNetListen, SocketAccess{Protocol: on.Protocol, Host: on.Host, Port: on.Port, Grant: grant}, granted, "the address "+on.Host+" isn't granted")
	return ListenPermit{socket: socket}, refusal
}

func (r *DoorRequest) Accept(listening ListenPermit) (AcceptPermit, *DoorRefusal) {
	access, err := listening.Access()
	if err != nil {
		return AcceptPermit{}, r.Refuse(DoorError{Code: DoorDenied, Message: err.Error()})
	}
	socket, refusal := r.open(permission.DoorNetListen, access, true, "")
	return AcceptPermit{listening: listening.socket, socket: socket}, refusal
}

func (r *DoorRequest) Reply(listening ListenPermit, to netip.AddrPort) (ReplyPermit, *DoorRefusal) {
	if _, err := listening.Access(); err != nil {
		return ReplyPermit{}, r.Refuse(DoorError{Code: DoorDenied, Message: err.Error()})
	}
	to = unmapped(to)
	senders := listening.socket.senders
	if _, granted := r.extension.grantFor(permission.DoorNetConnect, addressText(to.Addr())); !senders[to] && !granted {
		why := "sent nothing to this socket"
		if len(senders) >= MaxDoorNetPeers {
			why = fmt.Sprintf("isn't one of the first %s senders this socket remembers", permission.GroupDigits(MaxDoorNetPeers))
		}
		return ReplyPermit{}, r.Refuse(DoorError{Code: DoorDenied, Message: fmt.Sprintf("the address %s %s and isn't granted", to, why)})
	}
	return ReplyPermit{listening: listening.socket, to: to}, nil
}

func ReplyTarget(to netip.AddrPort) DoorNet {
	return DoorNet{Protocol: NetUDP, Host: addressText(to.Addr()), Port: int(to.Port())}
}

func hostNotGranted(host string) string { return "the host " + host + " isn't granted" }

type WebRequest struct {
	request *DoorRequest
	asked   bool
	sent    int
	refused *DoorRefusal
}

func (r *DoorRequest) Web() *WebRequest { return &WebRequest{request: r} }

func WebHost(target *url.URL) (string, error) {
	if target.Scheme != "http" && target.Scheme != "https" {
		return "", fmt.Errorf("the scheme %q isn't http or https", target.Scheme)
	}
	if target.Host == "" {
		return "", errors.New("the URL has no host")
	}
	return normalHost(target.Hostname())
}

func (w *WebRequest) Ask(target *url.URL) (string, *DoorRefusal) {
	if w == nil || w.request == nil {
		return "", &DoorRefusal{Problem: DoorError{Code: DoorDenied, Message: errEmptyPermit.Error()}, Unrecorded: true}
	}
	if w.refused != nil {
		return "", w.refused
	}
	var grant string
	if grant, w.refused = w.judge(target); w.refused != nil {
		return "", w.refused
	}
	w.asked = true
	return grant, nil
}

func (w *WebRequest) judge(target *url.URL) (string, *DoorRefusal) {
	if w.asked {
		w.sent++
	}
	host, err := WebHost(target)
	grant, granted := w.request.extension.grantFor(permission.DoorHTTP, host)
	if w.asked {
		switch {
		case w.sent > 1+MaxDoorHTTPRedirects:
			return "", &DoorRefusal{Problem: DoorError{Code: DoorFailed, Message: fmt.Sprintf("stopped after %d redirects", MaxDoorHTTPRedirects)}, Unrecorded: true}
		case err != nil:
			return "", &DoorRefusal{Problem: DoorError{Code: DoorFailed, Message: err.Error()}, Unrecorded: true}
		case !granted:
			return "", &DoorRefusal{Problem: DoorError{Code: DoorDenied, Message: "redirected to " + host + ", which isn't granted"}, Unrecorded: true}
		}
		return grant, nil
	}
	if closed := w.request.Closed(permission.DoorHTTP); closed != nil {
		return "", closed
	}
	switch {
	case err != nil:
		return "", w.request.Refuse(DoorError{Code: DoorBadRequest, Message: err.Error()})
	case !granted:
		return "", w.request.Refuse(DoorError{Code: DoorDenied, Message: hostNotGranted(host)})
	}
	return grant, w.request.Operation()
}
