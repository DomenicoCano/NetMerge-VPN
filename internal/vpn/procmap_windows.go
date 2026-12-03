//go:build windows

package vpn

import (
	"math/bits"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi               = windows.NewLazySystemDLL("iphlpapi.dll")
	pGetExtendedTcpTable   = iphlpapi.NewProc("GetExtendedTcpTable")
	pGetExtendedUdpTable   = iphlpapi.NewProc("GetExtendedUdpTable")
	pGetIpForwardTable     = iphlpapi.NewProc("GetIpForwardTable")
)

const (
	afInet  = 2
	afInet6 = 23

	tcpTableOwnerPIDAll = 5
	udpTableOwnerPID    = 1

	tcpStateListen = 2
)

type mibTCPRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPID  uint32
}

type mibTCP6RowOwnerPID struct {
	LocalAddr     [16]byte
	LocalScopeID  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeID uint32
	RemotePort    uint32
	State         uint32
	OwningPID     uint32
}

type mibUDPRowOwnerPID struct {
	LocalAddr uint32
	LocalPort uint32
	OwningPID uint32
}

type mibUDP6RowOwnerPID struct {
	LocalAddr    [16]byte
	LocalScopeID uint32
	LocalPort    uint32
	OwningPID    uint32
}

// ProcInfo describes the Windows process owning a socket.
type ProcInfo struct {
	PID  uint32
	Exe  string // lowercased executable base name, e.g. "xray.exe"
	Path string
}

// RunningApp is a deduplicated desktop/user application entry for UI process selection.
type RunningApp struct {
	Exe  string `json:"exe"`
	Path string `json:"path,omitempty"`
	PID  uint32 `json:"pid"`
}

type cachedProc struct {
	info ProcInfo
	at   time.Time
}

var procCache struct {
	mu sync.RWMutex
	m  map[uint32]cachedProc
}

var tableBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 64<<10)
		return &b
	},
}

type portSnapshot struct {
	mu      sync.Mutex
	builtAt time.Time
	ports   map[uint16]uint32
}

var (
	tcpSnap portSnapshot
	udpSnap portSnapshot
)

const portSnapTTL = 25 * time.Millisecond

func ntohs32(v uint32) uint16 {
	return bits.ReverseBytes16(uint16(v))
}

func resolvePID(pid uint32) ProcInfo {
	if pid == 0 {
		return ProcInfo{PID: 0}
	}
	now := time.Now()
	procCache.mu.RLock()
	if c, ok := procCache.m[pid]; ok && now.Sub(c.at) < 5*time.Second {
		procCache.mu.RUnlock()
		return c.info
	}
	procCache.mu.RUnlock()

	info := ProcInfo{PID: pid}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err == nil {
		defer windows.CloseHandle(h)
		buf := make([]uint16, 512)
		size := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) == nil && size > 0 {
			full := windows.UTF16ToString(buf[:size])
			info.Path = full
			info.Exe = strings.ToLower(filepath.Base(full))
		}
	}

	procCache.mu.Lock()
	if procCache.m == nil {
		procCache.m = make(map[uint32]cachedProc, 64)
	}
	if len(procCache.m) > 512 {
		for k, v := range procCache.m {
			if now.Sub(v.at) > 10*time.Second {
				delete(procCache.m, k)
			}
		}
	}
	procCache.m[pid] = cachedProc{info: info, at: now}
	procCache.mu.Unlock()
	return info
}

// FindTCPProcessByLocalPort finds the owning process for an IPv4 or IPv6 TCP socket by local port.
func FindTCPProcessByLocalPort(port uint16) (ProcInfo, bool) {
	tcpSnap.mu.Lock()
	if tcpSnap.ports != nil && time.Since(tcpSnap.builtAt) < portSnapTTL {
		if pid, ok := tcpSnap.ports[port]; ok {
			tcpSnap.mu.Unlock()
			return resolvePID(pid), true
		}
	}
	tcpSnap.ports = buildTCPPortMap(tcpSnap.ports)
	tcpSnap.builtAt = time.Now()
	pid, ok := tcpSnap.ports[port]
	tcpSnap.mu.Unlock()
	if !ok {
		return ProcInfo{}, false
	}
	return resolvePID(pid), true
}

// FindUDPProcessByLocalPort finds the owning process for an IPv4 or dual-stack IPv6 UDP socket by local port.
func FindUDPProcessByLocalPort(port uint16) (ProcInfo, bool) {
	udpSnap.mu.Lock()
	if udpSnap.ports != nil && time.Since(udpSnap.builtAt) < portSnapTTL {
		if pid, ok := udpSnap.ports[port]; ok {
			udpSnap.mu.Unlock()
			return resolvePID(pid), true
		}
	}
	udpSnap.ports = buildUDPPortMap(udpSnap.ports)
	udpSnap.builtAt = time.Now()
	pid, ok := udpSnap.ports[port]
	udpSnap.mu.Unlock()
	if !ok {
		return ProcInfo{}, false
	}
	return resolvePID(pid), true
}

func buildTCPPortMap(dst map[uint16]uint32) map[uint16]uint32 {
	if dst == nil {
		dst = make(map[uint16]uint32, 256)
	} else {
		clear(dst)
	}
	// Scan IPv6 first, then IPv4; prefer non-LISTEN active rows over LISTEN rows.
	listenPorts := make(map[uint16]uint32, 32)
	for _, fam := range []uint32{afInet6, afInet} {
		bp, n, ok := fetchTablePooled(pGetExtendedTcpTable, fam, tcpTableOwnerPIDAll)
		if !ok {
			continue
		}
		buf := *bp
		if len(buf) >= 4 {
			count := *(*uint32)(unsafe.Pointer(&buf[0]))
			if fam == afInet {
				rowSize := unsafe.Sizeof(mibTCPRowOwnerPID{})
				if uintptr(len(buf)) >= 4+uintptr(count)*rowSize {
					base := unsafe.Add(unsafe.Pointer(&buf[0]), 4)
					for i := uint32(0); i < count; i++ {
						row := (*mibTCPRowOwnerPID)(unsafe.Add(base, uintptr(i)*rowSize))
						p := ntohs32(row.LocalPort)
						if row.State != tcpStateListen {
							dst[p] = row.OwningPID
						} else {
							listenPorts[p] = row.OwningPID
						}
					}
				}
			} else {
				rowSize := unsafe.Sizeof(mibTCP6RowOwnerPID{})
				if uintptr(len(buf)) >= 4+uintptr(count)*rowSize {
					base := unsafe.Add(unsafe.Pointer(&buf[0]), 4)
					for i := uint32(0); i < count; i++ {
						row := (*mibTCP6RowOwnerPID)(unsafe.Add(base, uintptr(i)*rowSize))
						p := ntohs32(row.LocalPort)
						if row.State != tcpStateListen {
							dst[p] = row.OwningPID
						} else {
							listenPorts[p] = row.OwningPID
						}
					}
				}
			}
		}
		_ = n
		tableBufPool.Put(bp)
	}
	for p, pid := range listenPorts {
		if _, exists := dst[p]; !exists {
			dst[p] = pid
		}
	}
	return dst
}

func buildUDPPortMap(dst map[uint16]uint32) map[uint16]uint32 {
	if dst == nil {
		dst = make(map[uint16]uint32, 128)
	} else {
		clear(dst)
	}
	for _, fam := range []uint32{afInet6, afInet} {
		bp, _, ok := fetchTablePooled(pGetExtendedUdpTable, fam, udpTableOwnerPID)
		if !ok {
			continue
		}
		buf := *bp
		if len(buf) >= 4 {
			count := *(*uint32)(unsafe.Pointer(&buf[0]))
			if fam == afInet {
				rowSize := unsafe.Sizeof(mibUDPRowOwnerPID{})
				if uintptr(len(buf)) >= 4+uintptr(count)*rowSize {
					base := unsafe.Add(unsafe.Pointer(&buf[0]), 4)
					for i := uint32(0); i < count; i++ {
						row := (*mibUDPRowOwnerPID)(unsafe.Add(base, uintptr(i)*rowSize))
						dst[ntohs32(row.LocalPort)] = row.OwningPID
					}
				}
			} else {
				rowSize := unsafe.Sizeof(mibUDP6RowOwnerPID{})
				if uintptr(len(buf)) >= 4+uintptr(count)*rowSize {
					base := unsafe.Add(unsafe.Pointer(&buf[0]), 4)
					for i := uint32(0); i < count; i++ {
						row := (*mibUDP6RowOwnerPID)(unsafe.Add(base, uintptr(i)*rowSize))
						dst[ntohs32(row.LocalPort)] = row.OwningPID
					}
				}
			}
		}
		tableBufPool.Put(bp)
	}
	return dst
}

func fetchTablePooled(proc *windows.LazyProc, family, class uint32) (*[]byte, uint32, bool) {
	bp := tableBufPool.Get().(*[]byte)
	buf := *bp
	size := uint32(len(buf))
	for try := 0; try < 4; try++ {
		if int(size) > cap(buf) {
			buf = make([]byte, size)
			*bp = buf
		} else {
			buf = buf[:size]
		}
		r, _, _ := proc.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0, // unsorted
			uintptr(family),
			uintptr(class),
			0,
		)
		if r == uintptr(syscall.Errno(0)) {
			*bp = buf
			return bp, size, true
		}
		if r != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			tableBufPool.Put(bp)
			return nil, 0, false
		}
	}
	tableBufPool.Put(bp)
	return nil, 0, false
}

func fetchTable(proc *windows.LazyProc, family, class uint32) ([]byte, bool) {
	bp, _, ok := fetchTablePooled(proc, family, class)
	if !ok {
		return nil, false
	}
	out := append([]byte(nil), (*bp)...)
	tableBufPool.Put(bp)
	return out, true
}

var systemNoise = map[string]bool{
	"system": true, "registry": true, "smss.exe": true, "csrss.exe": true,
	"wininit.exe": true, "services.exe": true, "lsass.exe": true, "svchost.exe": true,
	"winlogon.exe": true, "fontdrvhost.exe": true, "dwm.exe": true, "conhost.exe": true,
	"audiodg.exe": true, "spoolsv.exe": true, "searchindexer.exe": true,
	"runtimebroker.exe": true, "sihost.exe": true, "taskhostw.exe": true,
	"ctfmon.exe": true, "dllhost.exe": true, "memory compression": true,
	"idle": true, "secure system": true, "vmmem": true, "wslservice.exe": true,
	"msedgewebview2.exe": true, "smartscreen.exe": true, "securityhealthservice.exe": true,
}

// ListRunningApps returns deduplicated user-facing running executables for the bypass picker UI.
func ListRunningApps() []RunningApp {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil
	}
	seen := make(map[string]RunningApp)
	for {
		name := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		if name != "" && !systemNoise[name] && !IsVPNCoreExe(name) {
			if _, exists := seen[name]; !exists {
				info := resolvePID(pe.ProcessID)
				exe := info.Exe
				if exe == "" {
					exe = name
				}
				seen[name] = RunningApp{Exe: exe, Path: info.Path, PID: pe.ProcessID}
			}
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	out := make([]RunningApp, 0, len(seen))
	for _, app := range seen {
		out = append(out, app)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Exe < out[j].Exe })
	return out
}
