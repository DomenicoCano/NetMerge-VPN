package gobridge

import (
	"bytes"
	"context"
	"fmt"
	stdnet "net"
	"sync"
	"sync/atomic"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	"github.com/xtls/xray-core/transport/internet"

	"net-merge/internal/engine"
	"net-merge/internal/nics"
)

var activeBalancer atomic.Pointer[engine.Balancer]

func init() {
	internet.UseAlternativeSystemDialer(&multiWanXrayDialer{})
}

func setXrayBalancer(b *engine.Balancer) {
	activeBalancer.Store(b)
}

// multiWanXrayDialer routes all outbound connections from embedded Xray-core through
// the shared Multi-WAN Balancer (Wi-Fi + 4G LTE/5G), falling back to a protected socket
// if no tracked NICs are active yet.
type multiWanXrayDialer struct{}

func (d *multiWanXrayDialer) DestIpAddress() xnet.IP { return nil }

func (d *multiWanXrayDialer) Dial(ctx context.Context, _ xnet.Address, dest xnet.Destination, _ *internet.SocketConfig) (xnet.Conn, error) {
	if dest.Address != nil && dest.Address.Family().IsIP() && dest.Address.IP().IsLoopback() {
		sd := stdnet.Dialer{Timeout: 4 * time.Second}
		return sd.DialContext(ctx, dest.Network.SystemString(), dest.NetAddr())
	}

	bal := activeBalancer.Load()
	if dest.Network == xnet.Network_UDP {
		var ip stdnet.IP
		if dest.Address.Family().IsIP() {
			ip = dest.Address.IP()
		} else {
			ips, err := resolveDomainViaBalancer(ctx, bal, dest.Address.Domain())
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("resolve UDP host %s: %w", dest.Address.String(), err)
			}
			ip = ips[0]
		}
		destAddr := &stdnet.UDPAddr{IP: ip, Port: int(dest.Port)}
		if bal != nil {
			fam := engine.Fam4
			if ip.To4() == nil {
				fam = engine.Fam6
			}
			if pc, err := bal.ListenUDP(ctx, fam, 0); err == nil {
				return &xnet.PacketConnWrapper{PacketConn: pc, Dest: destAddr}, nil
			}
		}
		lc := stdnet.ListenConfig{Control: nics.ForceHandleEgress(0, 0, false)}
		pc, err := lc.ListenPacket(ctx, "udp", ":0")
		if err != nil {
			return nil, err
		}
		return &xnet.PacketConnWrapper{PacketConn: pc, Dest: destAddr}, nil
	}

	host := dest.Address.String()
	port := int(dest.Port)
	if bal != nil && (bal.S.UsableCount(engine.Fam4) > 0 || bal.S.UsableCount(engine.Fam6) > 0) {
		if c, err := bal.DialPinned(ctx, host, port); err == nil {
			return c, nil
		}
	}

	sd := stdnet.Dialer{
		Timeout:   8 * time.Second,
		Control:   nics.ForceHandleEgress(0, 0, false),
		KeepAlive: 25 * time.Second,
	}
	return sd.DialContext(ctx, "tcp", dest.NetAddr())
}

func resolveDomainViaBalancer(ctx context.Context, bal *engine.Balancer, host string) ([]stdnet.IP, error) {
	if ip := stdnet.ParseIP(host); ip != nil {
		return []stdnet.IP{ip}, nil
	}
	var nh uint64
	var dnsServers []string
	if bal != nil {
		for _, sl := range bal.S.Snapshot() {
			if sl.Present && (sl.State == "up" || sl.State == "checking") {
				// Pick DNS from active slots if available
				break
			}
		}
	}
	_ = nh
	_ = dnsServers
	r := &stdnet.Resolver{
		PreferGo: true,
		Dial: func(dctx context.Context, network, address string) (stdnet.Conn, error) {
			if bal != nil && bal.S.UsableCount(engine.Fam4) > 0 {
				if c, err := bal.DialPinned(dctx, "77.88.8.8", 53); err == nil {
					return c, nil
				}
			}
			d := stdnet.Dialer{Timeout: 2 * time.Second, Control: nics.ForceHandleEgress(0, 0, false)}
			return d.DialContext(dctx, "udp4", "77.88.8.8:53")
		},
	}
	return r.LookupIP(ctx, "ip4", host)
}

// XrayRunner manages the lifecycle of the embedded xray-core instance.
type XrayRunner struct {
	mu       sync.Mutex
	inst     *xcore.Instance
	socks    string
	activeID string
}

func (x *XrayRunner) SocksAddr() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.socks
}

func (x *XrayRunner) Stop() {
	x.mu.Lock()
	inst := x.inst
	x.inst = nil
	x.socks = ""
	x.activeID = ""
	x.mu.Unlock()
	if inst != nil {
		_ = inst.Close()
	}
}

func (x *XrayRunner) Start(rawInput string) (string, error) {
	ln, err := stdnet.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("allocate local socks port: %w", err)
	}
	port := ln.Addr().(*stdnet.TCPAddr).Port
	_ = ln.Close()

	cfgBytes, err := BuildXrayConfigJSON(rawInput, "127.0.0.1", port)
	if err != nil {
		return "", err
	}
	pbConfig, err := serial.LoadJSONConfig(bytes.NewReader(cfgBytes))
	if err != nil {
		return "", fmt.Errorf("xray config error: %w", err)
	}
	inst, err := xcore.New(pbConfig)
	if err != nil {
		return "", fmt.Errorf("xray init error: %w", err)
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		return "", fmt.Errorf("xray start error: %w", err)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	x.mu.Lock()
	old := x.inst
	x.inst = inst
	x.socks = addr
	x.activeID = makeNodeID(rawInput)
	x.mu.Unlock()

	if old != nil {
		_ = old.Close()
	}
	return addr, nil
}
