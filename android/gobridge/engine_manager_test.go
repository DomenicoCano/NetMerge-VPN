package gobridge

import (
	"net/netip"
	"testing"
)

func TestEngineHotToggleVPNAndDirect(t *testing.T) {
	mgr := NewEngineManager()
	mgr.UpdateNetworks([]AndroidNetwork{
		{Name: "wlan0", Alias: "Wi-Fi", Kind: "wifi", NetHandle: 1001, IPv4: "192.168.1.42"},
		{Name: "rmnet0", Alias: "4G LTE", Kind: "phone", NetHandle: 2002, IPv4: "10.0.0.2", Phone: true},
	})

	// 1. Direct mode (VPN OFF)
	if err := mgr.UpdateConfig(EngineConfig{
		Merging:    true,
		VPNEnabled: false,
		Strategy:   "smart",
	}); err != nil {
		t.Fatalf("Direct mode UpdateConfig failed: %v", err)
	}
	st := mgr.SnapshotState()
	if st.VPNEnabled {
		t.Fatalf("expected VPNEnabled=false")
	}
	if len(st.Adapters) != 2 {
		t.Fatalf("expected 2 adapters, got %d", len(st.Adapters))
	}

	// 2. Switch VPN ON with a VLESS Reality node (valid 32-byte Base64URL X25519 pbk)
	vlessURI := "vless://11111111-2222-3333-4444-555555555555@127.0.0.1:19443?type=tcp&security=reality&pbk=AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE&fp=chrome&sni=example.com&sid=ab12&flow=xtls-rprx-vision#TestNode"
	if err := mgr.UpdateConfig(EngineConfig{
		Merging:    true,
		VPNEnabled: true,
		VPNNodeRaw: vlessURI,
		KillSwitch: true,
		Strategy:   "max",
		BypassUIDs: []int{10234},
	}); err != nil {
		t.Fatalf("VPN ON UpdateConfig failed: %v", err)
	}
	st = mgr.SnapshotState()
	if !st.VPNEnabled || !st.VPNActive {
		t.Fatalf("expected VPNEnabled & VPNActive, got %+v", st)
	}
	if st.Strategy != "max" {
		t.Fatalf("expected strategy max, got %s", st.Strategy)
	}

	// 3. Hot-toggle back to VPN OFF
	if err := mgr.UpdateConfig(EngineConfig{
		Merging:    true,
		VPNEnabled: false,
		Strategy:   "failover",
	}); err != nil {
		t.Fatalf("VPN OFF hot toggle failed: %v", err)
	}
	st = mgr.SnapshotState()
	if st.VPNEnabled || st.VPNActive {
		t.Fatalf("expected VPN disabled after hot toggle, got %+v", st)
	}

	// 4. Verify UID bypass hook works
	SetOwnerUIDResolver(func(proto int, srcIP string, srcPort int, dstIP string, dstPort int) int {
		if dstPort == 443 {
			return 10234
		}
		return 10099
	})
	defer SetOwnerUIDResolver(nil)
	_ = mgr.UpdateConfig(EngineConfig{BypassUIDs: []int{10234}})
	if !mgr.shouldBypassByUID("tcp", netip.MustParseAddr("198.18.0.1"), 50000, netip.MustParseAddr("1.1.1.1"), 443) {
		t.Fatalf("expected UID 10234 to trigger bypass")
	}
	if mgr.shouldBypassByUID("tcp", netip.MustParseAddr("198.18.0.1"), 50001, netip.MustParseAddr("1.1.1.1"), 80) {
		t.Fatalf("did not expect UID 10099 to trigger bypass")
	}

	mgr.Stop()
}
