package network

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
)

const tlsCloseWait = time.Second

type deadlinePassed struct{ error }

func endedBy(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return deadlinePassed{err}
	}
	return err
}

func TimedOut(err error) bool {
	if _, passed := errors.AsType[deadlinePassed](err); passed {
		return true
	}
	timeout, ok := errors.AsType[net.Error](err)
	return ok && timeout.Timeout()
}

func AlreadyClosed(err error) bool { return errors.Is(err, net.ErrClosed) }

func address(access domain.SocketAccess) (string, error) {
	if access.Host == "" {
		return "", errors.New("the permit names no host")
	}
	return domain.HostPort(access.Host, access.Port), nil
}

type Conn struct {
	conn net.Conn
	tcp  *net.TCPConn
	tls  *tls.Conn
	end  func()
}

func Connect(ctx context.Context, permit domain.ConnectPermit, timeout time.Duration) (_ *Conn, err error) {
	access, err := permit.Open()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			permit.End()
		}
	}()
	to, err := address(access)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, access.Protocol, to)
	if err != nil {
		return nil, endedBy(ctx, err)
	}
	c := &Conn{conn: conn, end: permit.End}
	if tcp, ok := conn.(*net.TCPConn); ok {
		c.tcp = tcp
	}
	return c, nil
}

func (c *Conn) Local() string { return c.conn.LocalAddr().String() }

func (c *Conn) Remote() string { return c.conn.RemoteAddr().String() }

func (c *Conn) Secure() bool { return c.tls != nil }

func (c *Conn) Read(ctx context.Context, buf []byte, timeout time.Duration) (int, error) {
	done, err := waitOn(ctx, c.conn.SetReadDeadline, timeout)
	if err != nil {
		return 0, err
	}
	n, err := c.conn.Read(buf)
	return n, errors.Join(err, done())
}

func (c *Conn) Write(ctx context.Context, data []byte, timeout time.Duration) (int, error) {
	done, err := waitOn(ctx, c.conn.SetWriteDeadline, timeout)
	if err != nil {
		return 0, err
	}
	n, err := c.conn.Write(data)
	return n, errors.Join(err, done())
}

func (c *Conn) CloseWrite() error {
	if c.tls != nil {
		if err := c.tls.CloseWrite(); err != nil {
			return err
		}
	}
	return c.tcp.CloseWrite()
}

func (c *Conn) Close() error {
	c.end()
	if c.tls == nil {
		return c.conn.Close()
	}
	if err := c.tcp.SetWriteDeadline(time.Now().Add(tlsCloseWait)); err != nil {
		return errors.Join(err, c.tcp.Close())
	}
	return c.tls.Close()
}

type Listener struct {
	listener *net.TCPListener
	permit   domain.ListenPermit
}

func bind[T any](permit domain.ListenPermit, protocol string, open func(address string) (T, error)) (_ T, err error) {
	var none T
	access, err := permit.Open()
	if err != nil {
		return none, err
	}
	defer func() {
		if err != nil {
			permit.End()
		}
	}()
	if access.Protocol != protocol {
		return none, fmt.Errorf("the permit is for %s, not %s", access.Protocol, protocol)
	}
	on, err := address(access)
	if err != nil {
		return none, err
	}
	return open(on)
}

func Listen(ctx context.Context, permit domain.ListenPermit) (*Listener, error) {
	return bind(permit, domain.NetTCP, func(address string) (*Listener, error) {
		l, err := (&net.ListenConfig{}).Listen(ctx, domain.NetTCP, address)
		if err != nil {
			return nil, err
		}
		tcp, ok := l.(*net.TCPListener)
		if !ok {
			return nil, errors.Join(errors.New("the listener isn't TCP"), l.Close())
		}
		return &Listener{listener: tcp, permit: permit}, nil
	})
}

func (l *Listener) Local() string { return l.listener.Addr().String() }

func (l *Listener) Accept(ctx context.Context, permit domain.AcceptPermit, timeout time.Duration) (_ *Conn, err error) {
	if err := permit.OpenFrom(l.permit); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			permit.End()
		}
	}()
	done, err := waitOn(ctx, l.listener.SetDeadline, timeout)
	if err != nil {
		return nil, err
	}
	conn, err := l.listener.AcceptTCP()
	if err = errors.Join(err, done()); err != nil {
		if conn != nil {
			err = errors.Join(err, conn.Close())
		}
		return nil, err
	}
	return &Conn{conn: conn, tcp: conn, end: permit.End}, nil
}

func (l *Listener) Close() error {
	l.permit.End()
	return l.listener.Close()
}

type Packets struct {
	socket *net.UDPConn
	permit domain.ListenPermit
}

func ListenPackets(ctx context.Context, permit domain.ListenPermit) (*Packets, error) {
	return bind(permit, domain.NetUDP, func(address string) (*Packets, error) {
		pc, err := (&net.ListenConfig{}).ListenPacket(ctx, domain.NetUDP, address)
		if err != nil {
			return nil, err
		}
		udp, ok := pc.(*net.UDPConn)
		if !ok {
			return nil, errors.Join(errors.New("the socket isn't UDP"), pc.Close())
		}
		return &Packets{socket: udp, permit: permit}, nil
	})
}

func (p *Packets) Local() string { return p.socket.LocalAddr().String() }

func (p *Packets) Read(ctx context.Context, buf []byte, timeout time.Duration) (int, netip.AddrPort, error) {
	done, err := waitOn(ctx, p.socket.SetReadDeadline, timeout)
	if err != nil {
		return 0, netip.AddrPort{}, err
	}
	n, from, err := p.socket.ReadFromUDPAddrPort(buf)
	if err = errors.Join(err, done()); err != nil {
		return 0, netip.AddrPort{}, err
	}
	from, err = p.permit.Heard(from)
	return n, from, err
}

func (p *Packets) Reply(ctx context.Context, permit domain.ReplyPermit, data []byte, timeout time.Duration) (int, error) {
	to, err := permit.Address(p.permit)
	if err != nil {
		return 0, err
	}
	done, err := waitOn(ctx, p.socket.SetWriteDeadline, timeout)
	if err != nil {
		return 0, err
	}
	n, err := p.socket.WriteToUDPAddrPort(data, to)
	return n, errors.Join(err, done())
}

func (p *Packets) Close() error {
	p.permit.End()
	return p.socket.Close()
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
