//go:build !windows

package vpn

import "strings"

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

func IsVPNCoreExe(exe string) bool {
	switch strings.ToLower(exe) {
	case "xray", "xray.exe", "sing-box", "sing-box.exe", "v2ray", "v2ray.exe", "mihomo", "clash":
		return true
	}
	return false
}

func Detect(string, int) Status { return Status{} }
