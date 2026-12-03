package vpn

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

type dnsMsg struct {
	payload []byte
	from    net.Addr
}

// dnsOverSOCKS5PacketConn tunnels UDP:53 DNS requests over RFC 1035 TCP-framed DNS
// through the local VPN SOCKS5 proxy so DNS works reliably without leaks even when
// the upstream VPN server or proxy disables UDP relay.
type dnsOverSOCKS5PacketConn struct {
	socksAddr string
	target    net.Addr
	inCh      chan dnsMsg
	closed    chan struct{}
	once      sync.Once
}

func newDNSOverSOCKS5PacketConn(socksAddr string, dstIP net.IP) *dnsOverSOCKS5PacketConn {
	if dstIP == nil {
		dstIP = net.ParseIP("8.8.8.8")
	}
	return &dnsOverSOCKS5PacketConn{
		socksAddr: socksAddr,
		target:    &net.UDPAddr{IP: dstIP, Port: 53},
		inCh:      make(chan dnsMsg, 16),
		closed:    make(chan struct{}),
	}
}

func (c *dnsOverSOCKS5PacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case <-c.closed:
		return 0, nil, net.ErrClosed
	case m, ok := <-c.inCh:
		if !ok {
			return 0, nil, net.ErrClosed
		}
		n := copy(p, m.payload)
		return n, m.from, nil
	}
}

func (c *dnsOverSOCKS5PacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
	}
	dstHost := "8.8.8.8"
	dstPort := 53
	if ua, ok := addr.(*net.UDPAddr); ok && ua.IP != nil {
		dstHost = ua.IP.String()
		if ua.Port > 0 {
			dstPort = ua.Port
		}
	} else if ua, ok := c.target.(*net.UDPAddr); ok && ua.IP != nil {
		dstHost = ua.IP.String()
	}

	req := append([]byte(nil), p...)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		conn, err := dialSOCKS5TCP(ctx, c.socksAddr, dstHost, dstPort)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))

		frame := make([]byte, 2+len(req))
		binary.BigEndian.PutUint16(frame[:2], uint16(len(req)))
		copy(frame[2:], req)
		if _, err := conn.Write(frame); err != nil {
			return
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			return
		}
		respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if respLen <= 0 || respLen > 65535 {
			return
		}
		resp := make([]byte, respLen)
		if _, err := io.ReadFull(conn, resp); err != nil {
			return
		}
		from := addr
		if from == nil {
			from = c.target
		}
		select {
		case <-c.closed:
		case c.inCh <- dnsMsg{payload: resp, from: from}:
		default:
		}
	}()
	return len(p), nil
}

func (c *dnsOverSOCKS5PacketConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *dnsOverSOCKS5PacketConn) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0}
}

func (c *dnsOverSOCKS5PacketConn) SetDeadline(t time.Time) error      { return nil }
func (c *dnsOverSOCKS5PacketConn) SetReadDeadline(t time.Time) error  { return nil }
func (c *dnsOverSOCKS5PacketConn) SetWriteDeadline(t time.Time) error { return nil }

var errUDPUnsupported = errors.New("socks5 udp associate unsupported")
