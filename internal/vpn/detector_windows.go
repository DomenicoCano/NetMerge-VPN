//go:build windows

package vpn

import (
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Status describes the currently detected local VPN client and proxy setup.
type Status struct {
	Detected        bool     `json:"detected"`
	AppName         string   `json:"app_name"`
	CoreExe         string   `json:"core_exe"`
	CorePIDs        []uint32 `json:"core_pids,omitempty"`
	SocksAddr       string   `json:"socks_addr"`
	SocksVerified   bool     `json:"socks_verified"`
	SysProxyEnabled bool     `json:"sys_proxy_enabled"`
	SysProxyAddr    string   `json:"sys_proxy_addr,omitempty"`
	ConflictWarning string   `json:"conflict_warning,omitempty"`
}

var vpnCoreExes = map[string]string{
	"xray.exe":         "Xray",
	"happd.exe":        "Happ",
	"sing-box.exe":     "sing-box",
	"v2ray.exe":        "V2Ray",
	"mihomo.exe":       "Mihomo",
	"clash.exe":        "Clash",
	"clash-meta.exe":   "Clash Meta",
	"hiddifycli.exe":   "Hiddify",
	"nekobox_core.exe": "NekoBox",
}

var vpnGUIExes = map[string]string{
	"happ.exe":        "Happ",
	"v2rayn.exe":      "v2rayN",
	"hiddify.exe":     "Hiddify",
	"nekobox.exe":     "NekoBox",
	"clash-verge.exe": "Clash Verge",
	"flclash.exe":     "FlClash",
}

// IsVPNCoreExe reports whether exe (case-insensitive basename) is a VPN core or our own binary.
func IsVPNCoreExe(exe string) bool {
	e := strings.ToLower(exe)
	_, ok := vpnCoreExes[e]
	return ok
}

type socksProbeCacheEntry struct {
	ok bool
	at time.Time
}

var socksCache struct {
	mu sync.Mutex
	m  map[string]socksProbeCacheEntry
}

func probeSocks5Cached(addr string) bool {
	now := time.Now()
	socksCache.mu.Lock()
	if c, ok := socksCache.m[addr]; ok && now.Sub(c.at) < 12*time.Second {
		socksCache.mu.Unlock()
		return c.ok
	}
	socksCache.mu.Unlock()

	ok := probeSocks5Once(addr)

	socksCache.mu.Lock()
	if socksCache.m == nil {
		socksCache.m = map[string]socksProbeCacheEntry{}
	}
	socksCache.m[addr] = socksProbeCacheEntry{ok: ok, at: now}
	socksCache.mu.Unlock()
	return ok
}

func probeSocks5Once(addr string) bool {
	c, err := net.DialTimeout("tcp4", addr, 300*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := c.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return false
	}
	var resp [2]byte
	if _, err := c.Read(resp[:]); err != nil {
		return false
	}
	return resp[0] == 0x05 && resp[1] != 0xff
}

// Detect inspects active VPN processes, local SOCKS5 listeners, Windows system proxy,
// and potential competing TUN routes (excluding ownTunIdx).
func Detect(overrideSocksAddr string, ownTunIdx int) Status {
	var st Status
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	var corePIDs []uint32
	corePIDSet := map[uint32]bool{}
	var coreNames []string
	var guiNames []string
	seenCore := map[string]bool{}
	seenGUI := map[string]bool{}
	selfPID := uint32(os.Getpid())

	if err == nil {
		var pe windows.ProcessEntry32
		pe.Size = uint32(unsafe.Sizeof(pe))
		if windows.Process32First(snap, &pe) == nil {
			for {
				if pe.ProcessID != selfPID {
					exe := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
					if _, ok := vpnCoreExes[exe]; ok {
						corePIDs = append(corePIDs, pe.ProcessID)
						corePIDSet[pe.ProcessID] = true
						if !seenCore[exe] {
							seenCore[exe] = true
							coreNames = append(coreNames, exe)
						}
					}
					if label, ok := vpnGUIExes[exe]; ok && !seenGUI[label] {
						seenGUI[label] = true
						guiNames = append(guiNames, label)
					}
				}
				if windows.Process32Next(snap, &pe) != nil {
					break
				}
			}
		}
		windows.CloseHandle(snap)
	}

	st.CorePIDs = corePIDs
	if len(coreNames) > 0 {
		st.CoreExe = coreNames[0]
		if len(guiNames) > 0 {
			st.AppName = fmt.Sprintf("%s (%s)", guiNames[0], coreNames[0])
		} else {
			st.AppName = vpnCoreExes[coreNames[0]] + " (" + coreNames[0] + ")"
		}
		st.Detected = true
	} else if len(guiNames) > 0 {
		st.AppName = guiNames[0]
	}

	st.SysProxyEnabled, st.SysProxyAddr = readSystemProxy()

	if override := strings.TrimSpace(overrideSocksAddr); override != "" && override != "auto" {
		st.SocksAddr = override
		st.SocksVerified = probeSocks5Cached(override)
		if st.SocksVerified {
			st.Detected = true
			if st.AppName == "" {
				st.AppName = "SOCKS5 (" + override + ")"
			}
		}
	} else {
		ports := findListenPorts(corePIDSet)
		for _, p := range ports {
			addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(p)))
			if probeSocks5Cached(addr) {
				st.SocksAddr = addr
				st.SocksVerified = true
				st.Detected = true
				break
			}
		}
		if st.SocksAddr == "" && st.Detected {
			// Fallback common ports if listener check couldn't verify yet
			for _, candidate := range []string{"127.0.0.1:10808", "127.0.0.1:1080", "127.0.0.1:7890", "127.0.0.1:2080"} {
				if probeSocks5Cached(candidate) {
					st.SocksAddr = candidate
					st.SocksVerified = true
					break
				}
			}
		}
	}

	st.ConflictWarning = detectCompetingTUN(ownTunIdx)
	return st
}

func findListenPorts(pids map[uint32]bool) []uint16 {
	if len(pids) == 0 {
		return nil
	}
	portSet := map[uint16]bool{}
	if buf, ok := fetchTable(pGetExtendedTcpTable, afInet, tcpTableOwnerPIDAll); ok && len(buf) >= 4 {
		n := *(*uint32)(unsafe.Pointer(&buf[0]))
		rowSize := unsafe.Sizeof(mibTCPRowOwnerPID{})
		if uintptr(len(buf)) >= 4+uintptr(n)*rowSize {
			base := unsafe.Add(unsafe.Pointer(&buf[0]), 4)
			for i := uint32(0); i < n; i++ {
				row := (*mibTCPRowOwnerPID)(unsafe.Add(base, uintptr(i)*rowSize))
				if row.State == tcpStateListen && pids[row.OwningPID] {
					// 127.0.0.1 (0x0100007F) or 0.0.0.0 (0)
					if row.LocalAddr == 0 || row.LocalAddr == 0x0100007F {
						portSet[ntohs32(row.LocalPort)] = true
					}
				}
			}
		}
	}
	if buf, ok := fetchTable(pGetExtendedTcpTable, afInet6, tcpTableOwnerPIDAll); ok && len(buf) >= 4 {
		n := *(*uint32)(unsafe.Pointer(&buf[0]))
		rowSize := unsafe.Sizeof(mibTCP6RowOwnerPID{})
		if uintptr(len(buf)) >= 4+uintptr(n)*rowSize {
			base := unsafe.Add(unsafe.Pointer(&buf[0]), 4)
			for i := uint32(0); i < n; i++ {
				row := (*mibTCP6RowOwnerPID)(unsafe.Add(base, uintptr(i)*rowSize))
				if row.State == tcpStateListen && pids[row.OwningPID] {
					ip := net.IP(row.LocalAddr[:])
					if ip.IsLoopback() || ip.IsUnspecified() {
						portSet[ntohs32(row.LocalPort)] = true
					}
				}
			}
		}
	}

	preferred := []uint16{10808, 1080, 7890, 2080, 10801, 1081}
	var out []uint16
	used := map[uint16]bool{}
	for _, p := range preferred {
		if portSet[p] {
			out = append(out, p)
			used[p] = true
		}
	}
	var rest []uint16
	for p := range portSet {
		if !used[p] {
			rest = append(rest, p)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i] < rest[j] })
	return append(out, rest...)
}

func readSystemProxy() (bool, string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return false, ""
	}
	defer k.Close()
	en, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || en == 0 {
		return false, ""
	}
	srv, _, _ := k.GetStringValue("ProxyServer")
	return true, srv
}

type mibIPForwardRow struct {
	ForwardDest      uint32
	ForwardMask      uint32
	ForwardPolicy    uint32
	ForwardNextHop   uint32
	ForwardIfIndex   uint32
	ForwardType      uint32
	ForwardProto     uint32
	ForwardAge       uint32
	ForwardNextHopAS uint32
	ForwardMetric1   uint32
	ForwardMetric2   uint32
	ForwardMetric3   uint32
	ForwardMetric4   uint32
	ForwardMetric5   uint32
}

func detectCompetingTUN(ownTunIdx int) string {
	size := uint32(16 << 10)
	for try := 0; try < 4; try++ {
		buf := make([]byte, size)
		r, _, _ := pGetIpForwardTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0,
		)
		if r == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if r != uintptr(syscall.Errno(0)) || len(buf) < 4 {
			return ""
		}
		n := *(*uint32)(unsafe.Pointer(&buf[0]))
		rowSize := unsafe.Sizeof(mibIPForwardRow{})
		if uintptr(len(buf)) < 4+uintptr(n)*rowSize {
			return ""
		}
		base := unsafe.Add(unsafe.Pointer(&buf[0]), 4)
		for i := uint32(0); i < n; i++ {
			row := (*mibIPForwardRow)(unsafe.Add(base, uintptr(i)*rowSize))
			// Check for split /1 routes (0.0.0.0/1 or 128.0.0.0/1 -> mask 128.0.0.0 = 0x00000080 in little-endian).
			if (row.ForwardDest == 0 && row.ForwardMask == 0x00000080) ||
				(row.ForwardDest == 0x00000080 && row.ForwardMask == 0x00000080) {
				idx := int(row.ForwardIfIndex)
				if ownTunIdx != 0 && idx == ownTunIdx {
					continue
				}
				if ifc, err := net.InterfaceByIndex(idx); err == nil {
					if strings.EqualFold(ifc.Name, "net-merge") {
						continue
					}
					return fmt.Sprintf("Обнаружен конкурирующий TUN-адаптер %q (перехватывает весь трафик). Переключите Happ или другой VPN в режим «Системный прокси».", ifc.Name)
				}
				return "Обнаружен сторонний TUN-маршрут 0.0.0.0/1. Отключите TUN-режим внутри VPN-клиента и оставьте режим «Системный прокси»."
			}
		}
		return ""
	}
	return ""
}
