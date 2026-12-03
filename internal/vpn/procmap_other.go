//go:build !windows

package vpn

type ProcInfo struct {
	PID  uint32
	Exe  string
	Path string
}

type RunningApp struct {
	Exe  string `json:"exe"`
	Path string `json:"path,omitempty"`
	PID  uint32 `json:"pid"`
}

func FindTCPProcessByLocalPort(uint16) (ProcInfo, bool) { return ProcInfo{}, false }
func FindUDPProcessByLocalPort(uint16) (ProcInfo, bool) { return ProcInfo{}, false }
func ListRunningApps() []RunningApp                   { return nil }
