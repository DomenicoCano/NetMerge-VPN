//go:build !windows

package tun

// EnsureDriver is a no-op on non-Windows platforms.
func EnsureDriver() error { return nil }
