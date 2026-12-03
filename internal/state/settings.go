package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const settingsVersion = 1

// Settings are the tray and dashboard choices that have to outlive a restart.
type Settings struct {
	// PhoneCooling holds a phone hotspot to a lower speed after long heavy use (engine/phone.go).
	PhoneCooling bool `json:"phone_cooling"`
	// GameMode keeps new connections off a link that carries a game or a call (engine/flowconn.go).
	GameMode bool `json:"game_mode"`
	// NoUpdateCheck is the unticked Check For Updates box.
	NoUpdateCheck bool `json:"no_update_check"`
	// HideSpeed is the unticked Show Speed box.
	HideSpeed bool `json:"hide_speed"`

	// VPN integration & split-tunneling settings.
	VPNMode           string             `json:"vpn_mode,omitempty"`
	VPNSocksAddr      string             `json:"vpn_socks_addr,omitempty"`
	KillSwitch        bool               `json:"kill_switch,omitempty"`
	BypassProcesses   []string           `json:"bypass_processes,omitempty"`
	BypassConfigured  bool               `json:"bypass_configured,omitempty"`
	DisabledAdapters  []string           `json:"disabled_adapters,omitempty"`
	PhoneOverrides    map[string]bool    `json:"phone_overrides,omitempty"`
	AutoPauseDisabled bool               `json:"auto_pause_disabled,omitempty"`
	V6Mode            string             `json:"v6_mode,omitempty"`
	Strategy          string             `json:"strategy,omitempty"`
	DataCapsGB        map[string]float64 `json:"data_caps_gb,omitempty"`
}

// EffectiveStrategy returns the saved balancing strategy, defaulting to "smart".
func (s Settings) EffectiveStrategy() string {
	switch s.Strategy {
	case "max", "failover", "smart":
		return s.Strategy
	default:
		return "smart"
	}
}

// DefaultBypassProcesses are torrent downloaders pre-excluded from VPN routing by default
// so P2P swarms use all physical adapters directly without overloading or getting the VPN flagged.
func DefaultBypassProcesses() []string {
	return []string{"qbittorrent.exe", "utorrent.exe", "transmission-qt.exe"}
}

// EffectiveBypass returns the active list of executable names to bypass VPN routing.
func (s Settings) EffectiveBypass() []string {
	if s.BypassConfigured {
		return append([]string(nil), s.BypassProcesses...)
	}
	if len(s.BypassProcesses) > 0 {
		return append([]string(nil), s.BypassProcesses...)
	}
	return DefaultBypassProcesses()
}

// EffectiveVPNMode returns the configured VPN mode, defaulting to "vpn_protected".
func (s Settings) EffectiveVPNMode() string {
	if s.VPNMode == "" {
		return "vpn_protected"
	}
	return s.VPNMode
}

type settingsFile struct {
	Version int `json:"version"`
	Settings
}

// SettingsPath is where the settings live: next to limits.json, so on macOS they survive a reboot
// too (see LimitsPath).
func SettingsPath(dir string) string {
	return filepath.Join(limitsDir(dir), "settings.json")
}

// LoadSettings reads the saved settings. A missing file means the defaults, not an error.
func LoadSettings(dir string) (Settings, error) {
	b, err := os.ReadFile(SettingsPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var f settingsFile
	if err := json.Unmarshal(b, &f); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", SettingsPath(dir), err)
	}
	return f.Settings, nil
}

// SaveSettings writes the settings atomically, so a crash mid-write cannot leave a broken file.
func SaveSettings(dir string, s Settings) error {
	if err := os.MkdirAll(limitsDir(dir), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(settingsFile{Version: settingsVersion, Settings: s}, "", "  ")
	if err != nil {
		return err
	}
	tmp := SettingsPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return replaceFile(tmp, SettingsPath(dir))
}
