package vpn

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"

	"net-merge/internal/engine"
)

// Mode controls how Router handles flows captured by the virtual TUN adapter.
type Mode string

const (
	ModeVPNProtected Mode = "vpn_protected" // Wrap non-bypass apps into local VPN SOCKS5 + balance VPN core flows
	ModeSystemProxy  Mode = "system_proxy"  // Balance all raw TUN flows directly (relying on Windows system proxy)
	ModeDirect       Mode = "direct"        // Classic net-merge direct balancing without VPN routing
)

func ParseMode(s string) Mode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(ModeSystemProxy):
		return ModeSystemProxy
	case string(ModeDirect):
		return ModeDirect
	default:
		return ModeVPNProtected
	}
}

// Config controls VPN routing and split-tunnel exceptions.
type Config struct {
	Mode            Mode
	SocksAddr       string
	KillSwitch      bool
	BypassProcesses []string
}

// TrafficStats holds real-time throughput and cumulative counters split between VPN and direct bypass.
type TrafficStats struct {
	VPNBytesIn    int64   `json:"vpn_bytes_in"`
	VPNBytesOut   int64   `json:"vpn_bytes_out"`
	DirectBytesIn int64   `json:"direct_bytes_in"`
	DirectBytesOut int64  `json:"direct_bytes_out"`
	VPNRateIn     float64 `json:"vpn_rate_in"`  // bytes/s
	VPNRateOut    float64 `json:"vpn_rate_out"` // bytes/s
	DirectRateIn  float64 `json:"direct_rate_in"`
	DirectRateOut float64 `json:"direct_rate_out"`
	VPNActive     int64   `json:"vpn_active"`
	DirectActive  int64   `json:"direct_active"`
}

// Dialer abstracts Balancer so Router can be cleanly unit-tested without real NICs.
type Dialer interface {
	DialPinned(ctx context.Context, host string, port int) (net.Conn, error)
	ListenUDP(ctx context.Context, f engine.Family, appPort uint16) (net.PacketConn, error)
	V6Allowed() bool
}

// Router plugs into tun2socks as a proxy.Proxy. It inspects each socket's owning PID/executable
// to avoid looping VPN core flows, bypasses user-excluded apps directly over all physical NICs,
// and forwards regular apps through the local VPN SOCKS5 proxy.
type Router struct {
	bal     Dialer
	selfPID uint32

	mu          sync.RWMutex
	cfg         Config
	bypassSet   map[string]bool
	liveStatus  Status
	udpCapCache map[string]udpCapEntry

	findTCP func(port uint16) (ProcInfo, bool)
	findUDP func(port uint16) (ProcInfo, bool)

	// ShouldBypassFlow allows platforms without local port->PID tables (e.g. Android
	// ConnectivityManager.getConnectionOwnerUid) to route specific apps directly over Multi-WAN.
	ShouldBypassFlow func(proto string, srcIP netip.Addr, srcPort uint16, dstIP netip.Addr, dstPort uint16) bool

	// OnProxyError is called when dialing the local VPN SOCKS5 proxy fails so the
	// caller can refresh VPN detection immediately (e.g. after switching servers in Happ).
	OnProxyError func() Status

	vpnBytesIn, vpnBytesOut       atomic.Int64
	directBytesIn, directBytesOut atomic.Int64
	vpnActive, directActive       atomic.Int64

	tickMu                     sync.Mutex
	lastVPNIn, lastVPNOut      int64
	lastDirectIn, lastDirectOut int64
	vpnRateIn, vpnRateOut      float64
	directRateIn, directRateOut float64
}

type udpCapEntry struct {
	ok bool
	at time.Time
}

func NewRouter(bal Dialer, cfg Config) *Router {
	r := &Router{
		bal:         bal,
		selfPID:     uint32(os.Getpid()),
		udpCapCache: make(map[string]udpCapEntry),
		findTCP:     FindTCPProcessByLocalPort,
		findUDP:     FindUDPProcessByLocalPort,
	}
	r.SetConfig(cfg)
	return r
}

func (r *Router) SetConfig(cfg Config) {
	cfg.Mode = ParseMode(string(cfg.Mode))
	set := make(map[string]bool, len(cfg.BypassProcesses))
	for _, p := range cfg.BypassProcesses {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			set[p] = true
		}
	}
	r.mu.Lock()
	r.cfg = cfg
	r.bypassSet = set
	r.mu.Unlock()
}

func (r *Router) Config() Config {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := r.cfg
	out.BypassProcesses = append([]string(nil), r.cfg.BypassProcesses...)
	return out
}

func (r *Router) SetStatus(st Status) {
	r.mu.Lock()
	r.liveStatus = st
	r.mu.Unlock()
}

func (r *Router) Status() Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.liveStatus
}

func (r *Router) V6Allowed() bool {
	return r.bal.V6Allowed()
}

// Tick computes per-second VPN vs Direct bypass rates.
func (r *Router) Tick(dt time.Duration) {
	if dt <= 0 {
		return
	}
	sec := dt.Seconds()
	vIn, vOut := r.vpnBytesIn.Load(), r.vpnBytesOut.Load()
	dIn, dOut := r.directBytesIn.Load(), r.directBytesOut.Load()

	r.tickMu.Lock()
	r.vpnRateIn = float64(vIn-r.lastVPNIn) / sec
	r.vpnRateOut = float64(vOut-r.lastVPNOut) / sec
	r.directRateIn = float64(dIn-r.lastDirectIn) / sec
	r.directRateOut = float64(dOut-r.lastDirectOut) / sec
	r.lastVPNIn, r.lastVPNOut = vIn, vOut
	r.lastDirectIn, r.lastDirectOut = dIn, dOut
	r.tickMu.Unlock()
}

func (r *Router) Stats() TrafficStats {
	r.tickMu.Lock()
	defer r.tickMu.Unlock()
	return TrafficStats{
		VPNBytesIn:     r.vpnBytesIn.Load(),
		VPNBytesOut:    r.vpnBytesOut.Load(),
		DirectBytesIn:  r.directBytesIn.Load(),
		DirectBytesOut: r.directBytesOut.Load(),
		VPNRateIn:      r.vpnRateIn,
		VPNRateOut:     r.vpnRateOut,
		DirectRateIn:   r.directRateIn,
		DirectRateOut:  r.directRateOut,
		VPNActive:      r.vpnActive.Load(),
		DirectActive:   r.directActive.Load(),
	}
}

type routeDecision int

const (
	routeVPNCore  routeDecision = iota // VPN core outbound encrypted tunnel -> Balancer directly
	routeBypass                        // Bypass process or LAN/Tailscale -> Balancer directly
	routeViaProxy                      // Regular app -> forward to local VPN SOCKS5
)

func (r *Router) decide(proc ProcInfo, found bool, dstIP netip.Addr) (routeDecision, Mode, string, bool) {
	r.mu.RLock()
	cfg := r.cfg
	bypass := r.bypassSet
	st := r.liveStatus
	r.mu.RUnlock()

	socksAddr := strings.TrimSpace(cfg.SocksAddr)
	if socksAddr == "" || socksAddr == "auto" {
		socksAddr = st.SocksAddr
	}
	if found {
		if proc.PID == r.selfPID || IsVPNCoreExe(proc.Exe) {
			return routeVPNCore, cfg.Mode, socksAddr, cfg.KillSwitch
		}
		for _, corePID := range st.CorePIDs {
			if proc.PID == corePID {
				return routeVPNCore, cfg.Mode, socksAddr, cfg.KillSwitch
			}
		}
	}
	if cfg.Mode != ModeVPNProtected {
		return routeBypass, cfg.Mode, socksAddr, false
	}
	if isDirectPrefix(dstIP) {
		return routeBypass, cfg.Mode, socksAddr, false
	}
	if found && proc.Exe != "" && bypass[proc.Exe] {
		return routeBypass, cfg.Mode, socksAddr, false
	}
	return routeViaProxy, cfg.Mode, socksAddr, cfg.KillSwitch
}

var tailscalePrefix = netip.MustParsePrefix("100.64.0.0/10")

func isDirectPrefix(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return true
	}
	if ip.Is4() && tailscalePrefix.Contains(ip) {
		return true
	}
	return false
}

// DialContext routes TCP flows according to the owning process and VPN mode.
func (r *Router) DialContext(ctx context.Context, m *M.Metadata) (net.Conn, error) {
	dstIP := m.DstIP.Unmap()
	proc, found := r.findTCP(m.SrcPort)
	dec, _, socksAddr, killSwitch := r.decide(proc, found, dstIP)
	if dec == routeViaProxy && r.ShouldBypassFlow != nil && r.ShouldBypassFlow("tcp", m.SrcIP.Unmap(), m.SrcPort, dstIP, m.DstPort) {
		dec = routeBypass
		killSwitch = false
	}

	switch dec {
	case routeVPNCore:
		c, err := r.bal.DialPinned(ctx, dstIP.String(), int(m.DstPort))
		if err != nil {
			return nil, err
		}
		return r.wrapConn(c, true), nil

	case routeBypass:
		c, err := r.bal.DialPinned(ctx, dstIP.String(), int(m.DstPort))
		if err != nil {
			return nil, err
		}
		return r.wrapConn(c, false), nil

	default: // routeViaProxy
		if socksAddr != "" {
			c, err := dialSOCKS5TCP(ctx, socksAddr, dstIP.String(), int(m.DstPort))
			if err == nil {
				return r.wrapConn(c, true), nil
			}
			if r.OnProxyError != nil && ctx.Err() == nil {
				st := r.OnProxyError()
				select {
				case <-ctx.Done():
				case <-time.After(120 * time.Millisecond):
				}
				retryAddr := socksAddr
				cfgAddr := strings.TrimSpace(r.Config().SocksAddr)
				if (cfgAddr == "" || cfgAddr == "auto") && st.SocksAddr != "" {
					retryAddr = st.SocksAddr
				}
				if retryAddr != "" && ctx.Err() == nil {
					if c2, err2 := dialSOCKS5TCP(ctx, retryAddr, dstIP.String(), int(m.DstPort)); err2 == nil {
						return r.wrapConn(c2, true), nil
					}
				}
			}
		}
		if killSwitch {
			return nil, errors.New("VPN не активен (включён Kill Switch)")
		}
		c, err := r.bal.DialPinned(ctx, dstIP.String(), int(m.DstPort))
		if err != nil {
			return nil, err
		}
		return r.wrapConn(c, false), nil
	}
}

// DialUDP routes UDP flows: VPN cores & bypass apps go straight to Balancer; regular apps
// use DNS-over-TCP (port 53) or SOCKS5 UDP ASSOCIATE when available.
func (r *Router) DialUDP(m *M.Metadata) (net.PacketConn, error) {
	dstIP := m.DstIP.Unmap()
	f := engine.Fam4
	if dstIP.Is6() {
		f = engine.Fam6
	}
	proc, found := r.findUDP(m.SrcPort)
	dec, _, socksAddr, killSwitch := r.decide(proc, found, dstIP)
	if dec == routeViaProxy && r.ShouldBypassFlow != nil && r.ShouldBypassFlow("udp", m.SrcIP.Unmap(), m.SrcPort, dstIP, m.DstPort) {
		dec = routeBypass
		killSwitch = false
	}

	switch dec {
	case routeVPNCore:
		pc, err := r.bal.ListenUDP(context.Background(), f, m.SrcPort)
		if err != nil {
			return nil, err
		}
		return r.wrapPacketConn(pc, true), nil

	case routeBypass:
		pc, err := r.bal.ListenUDP(context.Background(), f, m.SrcPort)
		if err != nil {
			return nil, err
		}
		return r.wrapPacketConn(pc, false), nil

	default: // routeViaProxy
		if socksAddr != "" {
			if m.DstPort == 53 {
				return r.wrapPacketConn(newDNSOverSOCKS5PacketConn(socksAddr, net.IP(dstIP.AsSlice())), true), nil
			}
			if r.supportsUDPAssociate(socksAddr) {
				pc, err := dialSOCKS5UDP(socksAddr)
				if err == nil {
					return r.wrapPacketConn(pc, true), nil
				}
			}
			// If QUIC UDP:443 cannot go over SOCKS5 UDP, reject cleanly so browsers fall back to TCP:443 over VPN.
			if m.DstPort == 443 {
				return nil, errUDPUnsupported
			}
		}
		if killSwitch {
			return nil, errors.New("UDP заблокирован (активен Kill Switch)")
		}
		pc, err := r.bal.ListenUDP(context.Background(), f, m.SrcPort)
		if err != nil {
			return nil, err
		}
		return r.wrapPacketConn(pc, false), nil
	}
}

func (r *Router) supportsUDPAssociate(socksAddr string) bool {
	now := time.Now()
	r.mu.RLock()
	e, ok := r.udpCapCache[socksAddr]
	r.mu.RUnlock()
	if ok && now.Sub(e.at) < 30*time.Second {
		return e.ok
	}

	pc, err := dialSOCKS5UDP(socksAddr)
	supported := err == nil
	if pc != nil {
		pc.Close()
	}

	r.mu.Lock()
	r.udpCapCache[socksAddr] = udpCapEntry{ok: supported, at: now}
	r.mu.Unlock()
	return supported
}

func (r *Router) wrapConn(c net.Conn, isVPN bool) net.Conn {
	if isVPN {
		r.vpnActive.Add(1)
		return &countedConn{Conn: c, in: &r.vpnBytesIn, out: &r.vpnBytesOut, active: &r.vpnActive}
	}
	r.directActive.Add(1)
	return &countedConn{Conn: c, in: &r.directBytesIn, out: &r.directBytesOut, active: &r.directActive}
}

func (r *Router) wrapPacketConn(pc net.PacketConn, isVPN bool) net.PacketConn {
	if isVPN {
		return &countedPacketConn{PacketConn: pc, in: &r.vpnBytesIn, out: &r.vpnBytesOut}
	}
	return &countedPacketConn{PacketConn: pc, in: &r.directBytesIn, out: &r.directBytesOut}
}

type countedConn struct {
	net.Conn
	in, out, active *atomic.Int64
	once            sync.Once
}

func (c *countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.in.Add(int64(n))
	}
	return n, err
}

func (c *countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.out.Add(int64(n))
	}
	return n, err
}

func (c *countedConn) release() {
	c.once.Do(func() { c.active.Add(-1) })
}

func (c *countedConn) CloseRead() error {
	c.release()
	if cr, ok := c.Conn.(interface{ CloseRead() error }); ok {
		return cr.CloseRead()
	}
	return nil
}

func (c *countedConn) CloseWrite() error {
	c.release()
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func (c *countedConn) Close() error {
	c.release()
	return c.Conn.Close()
}

type countedPacketConn struct {
	net.PacketConn
	in, out *atomic.Int64
}

func (c *countedPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	n, a, err := c.PacketConn.ReadFrom(p)
	if n > 0 {
		c.in.Add(int64(n))
	}
	return n, a, err
}

func (c *countedPacketConn) WriteTo(p []byte, a net.Addr) (int, error) {
	n, err := c.PacketConn.WriteTo(p, a)
	if n > 0 {
		c.out.Add(int64(n))
	}
	return n, err
}

// DialSOCKS5ForTest opens a TCP connection through the local VPN SOCKS5 proxy (used by Speedtest).
func DialSOCKS5ForTest(ctx context.Context, socksAddr, host string, port int) (net.Conn, error) {
	return dialSOCKS5TCP(ctx, socksAddr, host, port)
}

// dialSOCKS5TCP connects to a target via a local no-auth SOCKS5 proxy over loopback.
func dialSOCKS5TCP(ctx context.Context, socksAddr, host string, port int) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp4", socksAddr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	} else {
		_ = c.SetDeadline(time.Now().Add(8 * time.Second))
	}
	if err := socks5Handshake(c); err != nil {
		c.Close()
		return nil, err
	}
	req := buildSOCKS5AddrReq(0x01, host, port)
	if _, err := c.Write(req); err != nil {
		c.Close()
		return nil, err
	}
	if err := readSOCKS5Reply(c); err != nil {
		c.Close()
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}

func socks5Handshake(c net.Conn) error {
	if _, err := c.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return err
	}
	var rep [2]byte
	if _, err := io.ReadFull(c, rep[:]); err != nil {
		return err
	}
	if rep[0] != 0x05 || rep[1] != 0x00 {
		return fmt.Errorf("socks5 auth rejected: %x", rep[1])
	}
	return nil
}

func buildSOCKS5AddrReq(cmd byte, host string, port int) []byte {
	var buf []byte
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			buf = make([]byte, 4+4+2)
			buf[0], buf[1], buf[2], buf[3] = 0x05, cmd, 0x00, 0x01
			copy(buf[4:8], v4)
			binary.BigEndian.PutUint16(buf[8:10], uint16(port))
			return buf
		}
		v6 := ip.To16()
		buf = make([]byte, 4+16+2)
		buf[0], buf[1], buf[2], buf[3] = 0x05, cmd, 0x00, 0x04
		copy(buf[4:20], v6)
		binary.BigEndian.PutUint16(buf[20:22], uint16(port))
		return buf
	}
	if len(host) > 255 {
		host = host[:255]
	}
	buf = make([]byte, 4+1+len(host)+2)
	buf[0], buf[1], buf[2], buf[3] = 0x05, cmd, 0x00, 0x03
	buf[4] = byte(len(host))
	copy(buf[5:5+len(host)], host)
	binary.BigEndian.PutUint16(buf[5+len(host):], uint16(port))
	return buf
}

func readSOCKS5Reply(c net.Conn) error {
	_, err := readSOCKS5ReplyAddr(c)
	return err
}

func readSOCKS5ReplyAddr(c net.Conn) (*net.UDPAddr, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[0] != 0x05 || hdr[1] != 0x00 {
		return nil, fmt.Errorf("socks5 request failed: code %d", hdr[1])
	}
	var ip net.IP
	switch hdr[3] {
	case 0x01:
		var a [4]byte
		if _, err := io.ReadFull(c, a[:]); err != nil {
			return nil, err
		}
		ip = net.IP(a[:])
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return nil, err
		}
		b := make([]byte, l[0])
		if _, err := io.ReadFull(c, b); err != nil {
			return nil, err
		}
		ip = net.ParseIP(string(b))
	case 0x04:
		var a [16]byte
		if _, err := io.ReadFull(c, a[:]); err != nil {
			return nil, err
		}
		ip = net.IP(a[:])
	default:
		return nil, fmt.Errorf("socks5 unknown atyp %d", hdr[3])
	}
	var p [2]byte
	if _, err := io.ReadFull(c, p[:]); err != nil {
		return nil, err
	}
	port := int(binary.BigEndian.Uint16(p[:]))
	if ip == nil || ip.IsUnspecified() {
		ip = net.IPv4(127, 0, 0, 1)
	}
	return &net.UDPAddr{IP: ip, Port: port}, nil
}

type socks5UDPConn struct {
	ctrl  net.Conn
	udp   *net.UDPConn
	relay *net.UDPAddr
}

func dialSOCKS5UDP(socksAddr string) (net.PacketConn, error) {
	ctrl, err := net.DialTimeout("tcp4", socksAddr, 1*time.Second)
	if err != nil {
		return nil, err
	}
	_ = ctrl.SetDeadline(time.Now().Add(2 * time.Second))
	if err := socks5Handshake(ctrl); err != nil {
		ctrl.Close()
		return nil, err
	}
	req := buildSOCKS5AddrReq(0x03, "0.0.0.0", 0)
	if _, err := ctrl.Write(req); err != nil {
		ctrl.Close()
		return nil, err
	}
	relayAddr, err := readSOCKS5ReplyAddr(ctrl)
	if err != nil {
		ctrl.Close()
		return nil, err
	}
	_ = ctrl.SetDeadline(time.Time{})
	if relayAddr.Port == 0 {
		ctrl.Close()
		return nil, errUDPUnsupported
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		ctrl.Close()
		return nil, err
	}
	return &socks5UDPConn{ctrl: ctrl, udp: udp, relay: relayAddr}, nil
}

func (c *socks5UDPConn) ReadFrom(p []byte) (int, net.Addr, error) {
	buf := make([]byte, len(p)+64)
	for {
		n, _, err := c.udp.ReadFromUDP(buf)
		if err != nil {
			return 0, nil, err
		}
		if n < 8 || buf[2] != 0x00 { // drop fragmented or malformed SOCKS5 UDP packets
			continue
		}
		off := 4
		var ip net.IP
		switch buf[3] {
		case 0x01:
			if n < off+4+2 {
				continue
			}
			ip = net.IP(append([]byte(nil), buf[off:off+4]...))
			off += 4
		case 0x04:
			if n < off+16+2 {
				continue
			}
			ip = net.IP(append([]byte(nil), buf[off:off+16]...))
			off += 16
		default:
			continue
		}
		port := int(binary.BigEndian.Uint16(buf[off : off+2]))
		off += 2
		copied := copy(p, buf[off:n])
		return copied, &net.UDPAddr{IP: ip, Port: port}, nil
	}
}

func (c *socks5UDPConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	ua, ok := addr.(*net.UDPAddr)
	if !ok || ua.IP == nil {
		return 0, errors.New("invalid UDP target")
	}
	var hdr []byte
	if v4 := ua.IP.To4(); v4 != nil {
		hdr = make([]byte, 10)
		hdr[3] = 0x01
		copy(hdr[4:8], v4)
		binary.BigEndian.PutUint16(hdr[8:10], uint16(ua.Port))
	} else {
		v6 := ua.IP.To16()
		hdr = make([]byte, 22)
		hdr[3] = 0x04
		copy(hdr[4:20], v6)
		binary.BigEndian.PutUint16(hdr[20:22], uint16(ua.Port))
	}
	pkt := make([]byte, len(hdr)+len(p))
	copy(pkt, hdr)
	copy(pkt[len(hdr):], p)
	if _, err := c.udp.WriteToUDP(pkt, c.relay); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *socks5UDPConn) Close() error {
	_ = c.udp.Close()
	return c.ctrl.Close()
}

func (c *socks5UDPConn) LocalAddr() net.Addr                { return c.udp.LocalAddr() }
func (c *socks5UDPConn) SetDeadline(t time.Time) error      { return c.udp.SetDeadline(t) }
func (c *socks5UDPConn) SetReadDeadline(t time.Time) error  { return c.udp.SetReadDeadline(t) }
func (c *socks5UDPConn) SetWriteDeadline(t time.Time) error { return c.udp.SetWriteDeadline(t) }
