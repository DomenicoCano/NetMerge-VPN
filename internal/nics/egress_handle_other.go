//go:build !android

package nics

import "syscall"

// ForceHandleEgress delegates to ForceEgress on desktop platforms where interface index binds sockets.
func ForceHandleEgress(_ uint64, idx int, v6 bool) func(network, address string, c syscall.RawConn) error {
	return ForceEgress(idx, v6)
}
