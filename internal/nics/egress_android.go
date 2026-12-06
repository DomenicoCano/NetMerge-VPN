//go:build android

package nics

/*
#cgo LDFLAGS: -landroid
#include <android/multinetwork.h>
#include <errno.h>

static int bind_sock_to_net(uint64_t handle, int fd) {
    if (handle == 0) {
        return 0;
    }
    if (android_setsocknetwork((net_handle_t)handle, fd) != 0) {
        return errno ? errno : -1;
    }
    return 0;
}
*/
import "C"
import (
	"fmt"
	"sync/atomic"
	"syscall"
)

var protectHook atomic.Value // func(int) error

// SetAndroidProtect registers the VpnService.protect(fd) bridge callback.
func SetAndroidProtect(fn func(fd int) error) {
	protectHook.Store(fn)
}

// ProtectFD exempts fd from the local Android VpnService TUN routes.
func ProtectFD(fd int) error {
	if v := protectHook.Load(); v != nil {
		if fn, ok := v.(func(int) error); ok && fn != nil {
			return fn(fd)
		}
	}
	return nil
}

// ForceEgress protects the socket when no specific Android network handle is provided.
func ForceEgress(idx int, v6 bool) func(network, address string, c syscall.RawConn) error {
	return ForceHandleEgress(0, idx, v6)
}

// ForceHandleEgress protects fd from VPN capture and binds it to the Android networkHandle.
func ForceHandleEgress(netHandle uint64, _ int, _ bool) func(network, address string, c syscall.RawConn) error {
	return func(network, address string, c syscall.RawConn) error {
		var innerErr error
		err := c.Control(func(fd uintptr) {
			if perr := ProtectFD(int(fd)); perr != nil {
				innerErr = perr
				return
			}
			if netHandle != 0 {
				if rc := C.bind_sock_to_net(C.uint64_t(netHandle), C.int(fd)); rc != 0 {
					innerErr = fmt.Errorf("android_setsocknetwork(%d): errno %d", netHandle, int(rc))
				}
			}
		})
		if err != nil {
			return err
		}
		return innerErr
	}
}
