//go:build windows

package tun

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed embed/wintun.dll
var embeddedWintunDLL []byte

// EnsureDriver ensures the signed WireGuard wintun.dll is available in Windows' trusted
// DLL search path (System32 or next to the executable) without cluttering the user's Desktop.
func EnsureDriver() error {
	if len(embeddedWintunDLL) == 0 {
		return fmt.Errorf("embedded wintun.dll is empty")
	}
	wantHash := sha256.Sum256(embeddedWintunDLL)

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	sys32DLL := filepath.Join(sysRoot, "System32", "wintun.dll")
	if matchesSHA256(sys32DLL, wantHash[:]) {
		return nil
	}
	if err := writeAtomicDLL(sys32DLL, embeddedWintunDLL); err == nil {
		return nil
	}
	// If System32 already has a working wintun.dll (e.g. locked by an active service), keep using it.
	if info, err := os.Stat(sys32DLL); err == nil && info.Size() > 0 {
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	localDLL := filepath.Join(filepath.Dir(exe), "wintun.dll")
	if matchesSHA256(localDLL, wantHash[:]) {
		return nil
	}
	if err := writeAtomicDLL(localDLL, embeddedWintunDLL); err != nil {
		if info, serr := os.Stat(localDLL); serr == nil && info.Size() > 0 {
			return nil
		}
		return fmt.Errorf("could not extract wintun.dll to System32 or %s: %w", localDLL, err)
	}
	return nil
}

func matchesSHA256(path string, want []byte) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(b)
	return bytes.Equal(sum[:], want)
}

func writeAtomicDLL(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
