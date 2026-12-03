//go:build windows

package vpn

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindTCPAndDualStackUDPProcessByLocalPort(t *testing.T) {
	selfExe := strings.ToLower(filepath.Base(os.Args[0]))
	selfPID := uint32(os.Getpid())

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tcpPort := uint16(ln.Addr().(*net.TCPAddr).Port)

	info, ok := FindTCPProcessByLocalPort(tcpPort)
	if !ok {
		t.Fatalf("FindTCPProcessByLocalPort(%d) returned false", tcpPort)
	}
	if info.PID != selfPID || info.Exe != selfExe {
		t.Fatalf("TCP proc mismatch: got (%d, %q), want (%d, %q)", info.PID, info.Exe, selfPID, selfExe)
	}

	// Dual-stack "::" UDP socket (the exact pattern xray.exe uses on Windows).
	pc, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	udpPort := uint16(pc.LocalAddr().(*net.UDPAddr).Port)

	uinfo, ok := FindUDPProcessByLocalPort(udpPort)
	if !ok {
		t.Fatalf("FindUDPProcessByLocalPort(%d) returned false for dual-stack :: socket", udpPort)
	}
	if uinfo.PID != selfPID || uinfo.Exe != selfExe {
		t.Fatalf("UDP proc mismatch: got (%d, %q), want (%d, %q)", uinfo.PID, uinfo.Exe, selfPID, selfExe)
	}

	// Verify 25ms cache hit AND immediate miss-refresh on a brand new socket opened right after.
	if hit, hok := FindTCPProcessByLocalPort(tcpPort); !hok || hit.PID != selfPID {
		t.Fatalf("cached TCP hit failed: %+v ok=%v", hit, hok)
	}
	ln2, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	tcpPort2 := uint16(ln2.Addr().(*net.TCPAddr).Port)
	if info2, ok2 := FindTCPProcessByLocalPort(tcpPort2); !ok2 || info2.PID != selfPID {
		t.Fatalf("miss-refresh for brand-new socket port %d failed: %+v ok=%v", tcpPort2, info2, ok2)
	}
}

func TestListRunningAppsContainsSelf(t *testing.T) {
	apps := ListRunningApps()
	if len(apps) == 0 {
		t.Fatal("ListRunningApps returned empty slice")
	}
	selfExe := strings.ToLower(filepath.Base(os.Args[0]))
	for _, a := range apps {
		if a.Exe == selfExe {
			return
		}
	}
	t.Fatalf("expected %q in ListRunningApps()", selfExe)
}
