package vpn

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"testing"
	"time"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"

	"net-merge/internal/engine"
)

type fakeDialer struct {
	mu      sync.Mutex
	tcpDsts []string
	udpN    int
}

func (f *fakeDialer) DialPinned(ctx context.Context, host string, port int) (net.Conn, error) {
	f.mu.Lock()
	f.tcpDsts = append(f.tcpDsts, net.JoinHostPort(host, strconv.Itoa(port)))
	f.mu.Unlock()
	c1, c2 := net.Pipe()
	go func() {
		_, _ = io.WriteString(c2, "DIRECT")
		_ = c2.Close()
	}()
	return c1, nil
}

func (f *fakeDialer) ListenUDP(ctx context.Context, fam engine.Family, appPort uint16) (net.PacketConn, error) {
	f.mu.Lock()
	f.udpN++
	f.mu.Unlock()
	return net.ListenPacket("udp4", "127.0.0.1:0")
}

func (f *fakeDialer) V6Allowed() bool { return true }

func startMockSOCKS5(t *testing.T) (string, *[]string, *sync.Mutex) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	var mu sync.Mutex
	var targets []string

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				var hdr [2]byte
				if _, err := io.ReadFull(conn, hdr[:]); err != nil {
					return
				}
				methods := make([]byte, hdr[1])
				_, _ = io.ReadFull(conn, methods)
				_, _ = conn.Write([]byte{0x05, 0x00})

				var req [4]byte
				if _, err := io.ReadFull(conn, req[:]); err != nil {
					return
				}
				var host string
				switch req[3] {
				case 0x01:
					var a [4]byte
					_, _ = io.ReadFull(conn, a[:])
					host = net.IP(a[:]).String()
				case 0x04:
					var a [16]byte
					_, _ = io.ReadFull(conn, a[:])
					host = net.IP(a[:]).String()
				case 0x03:
					var l [1]byte
					_, _ = io.ReadFull(conn, l[:])
					b := make([]byte, l[0])
					_, _ = io.ReadFull(conn, b)
					host = string(b)
				}
				var p [2]byte
				_, _ = io.ReadFull(conn, p[:])
				port := binary.BigEndian.Uint16(p[:])

				mu.Lock()
				targets = append(targets, host)
				mu.Unlock()

				_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})

				if port == 53 {
					var lb [2]byte
					if _, err := io.ReadFull(conn, lb[:]); err != nil {
						return
					}
					n := int(binary.BigEndian.Uint16(lb[:]))
					q := make([]byte, n)
					if _, err := io.ReadFull(conn, q); err != nil {
						return
					}
					// Echo back DNS query with QR response bit set.
					if len(q) >= 4 {
						q[2] |= 0x80
					}
					resp := make([]byte, 2+len(q))
					binary.BigEndian.PutUint16(resp[:2], uint16(len(q)))
					copy(resp[2:], q)
					_, _ = conn.Write(resp)
					return
				}

				_, _ = io.WriteString(conn, "PROXY")
			}(c)
		}
	}()

	return ln.Addr().String(), &targets, &mu
}

func readAllStr(t *testing.T, c net.Conn) string {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	b, _ := io.ReadAll(c)
	c.Close()
	return string(b)
}

func TestRouterDecisions(t *testing.T) {
	socksAddr, proxyTargets, mu := startMockSOCKS5(t)
	bal := &fakeDialer{}
	r := NewRouter(bal, Config{
		Mode:            ModeVPNProtected,
		SocksAddr:       socksAddr,
		BypassProcesses: []string{"steam.exe"},
	})

	var mockProc ProcInfo
	r.findTCP = func(uint16) (ProcInfo, bool) { return mockProc, true }
	r.findUDP = func(uint16) (ProcInfo, bool) { return mockProc, true }

	meta := func(ip string, port uint16) *M.Metadata {
		return &M.Metadata{
			SrcPort: 50000,
			DstIP:   netip.MustParseAddr(ip),
			DstPort: port,
		}
	}

	// 1. VPN core exe -> direct via Balancer (no loop!)
	mockProc = ProcInfo{PID: 999, Exe: "xray.exe"}
	c, err := r.DialContext(context.Background(), meta("1.2.3.4", 443))
	if err != nil {
		t.Fatal(err)
	}
	if got := readAllStr(t, c); got != "DIRECT" {
		t.Fatalf("xray.exe got %q, want DIRECT", got)
	}

	// 2. Bypassed app -> direct via Balancer
	mockProc = ProcInfo{PID: 1000, Exe: "steam.exe"}
	c, err = r.DialContext(context.Background(), meta("1.2.3.4", 443))
	if err != nil {
		t.Fatal(err)
	}
	if got := readAllStr(t, c); got != "DIRECT" {
		t.Fatalf("steam.exe got %q, want DIRECT", got)
	}

	// 3. Tailscale CGNAT destination -> direct via Balancer even from chrome.exe
	mockProc = ProcInfo{PID: 1001, Exe: "chrome.exe"}
	c, err = r.DialContext(context.Background(), meta("100.64.10.5", 443))
	if err != nil {
		t.Fatal(err)
	}
	if got := readAllStr(t, c); got != "DIRECT" {
		t.Fatalf("tailscale CGNAT got %q, want DIRECT", got)
	}

	// 4. Regular app -> routed through local VPN SOCKS5
	mockProc = ProcInfo{PID: 1002, Exe: "discord.exe"}
	c, err = r.DialContext(context.Background(), meta("93.184.216.34", 443))
	if err != nil {
		t.Fatal(err)
	}
	if got := readAllStr(t, c); got != "PROXY" {
		t.Fatalf("discord.exe got %q, want PROXY", got)
	}

	// 5. DNS UDP:53 from regular app -> tunneled via DNS-over-TCP inside SOCKS5
	pc, err := r.DialUDP(meta("8.8.8.8", 53))
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	query := []byte{0x12, 0x34, 0x01, 0x00, 0x00, 0x01}
	if _, err := pc.WriteTo(query, &net.UDPAddr{IP: net.ParseIP("8.8.8.8"), Port: 53}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(query) || buf[2]&0x80 == 0 {
		t.Fatalf("unexpected DNS-over-SOCKS5 reply: len=%d data=%x", n, buf[:n])
	}

	mu.Lock()
	gotTargets := append([]string(nil), *proxyTargets...)
	mu.Unlock()
	if len(gotTargets) != 2 {
		t.Fatalf("expected 2 SOCKS5 proxy calls (TCP + DNS), got %v", gotTargets)
	}

	// 6. KillSwitch blocks when SOCKS5 is unreachable
	r.SetConfig(Config{Mode: ModeVPNProtected, SocksAddr: "127.0.0.1:1", KillSwitch: true})
	if _, err := r.DialContext(context.Background(), meta("93.184.216.34", 443)); err == nil {
		t.Fatal("expected error when KillSwitch=true and SOCKS5 is dead")
	}
}
