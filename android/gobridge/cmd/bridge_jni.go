//go:build android

package main

/*
#include "jni_helpers.h"
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"unsafe"

	"net-merge/android/gobridge"
	"net-merge/internal/nics"
)

func init() {
	nics.SetAndroidProtect(func(fd int) error {
		if C.nm_jni_protect_socket(C.int(fd)) == 0 {
			return fmt.Errorf("VpnService.protect(%d) returned false", fd)
		}
		return nil
	})
	gobridge.SetOwnerUIDResolver(func(proto int, srcIP string, srcPort int, dstIP string, dstPort int) int {
		cs := C.CString(srcIP)
		cd := C.CString(dstIP)
		uid := int(C.nm_jni_resolve_owner_uid(C.int(proto), cs, C.int(srcPort), cd, C.int(dstPort)))
		C.free(unsafe.Pointer(cs))
		C.free(unsafe.Pointer(cd))
		return uid
	})
}

func jstrToGo(env *C.JNIEnv, js C.jstring) string {
	cs := C.nm_jni_get_utf(env, js)
	if cs == nil {
		return ""
	}
	s := C.GoString(cs)
	C.nm_jni_release_utf(env, js, cs)
	return s
}

func goToJstr(env *C.JNIEnv, s string) C.jstring {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	return C.nm_jni_new_utf(env, cs)
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeStart
func Java_com_netmerge_vpn_core_GoBridge_nativeStart(env *C.JNIEnv, cls C.jclass, tunFd C.jint, mtu C.jint, configJson C.jstring) C.jstring {
	var cfg gobridge.EngineConfig
	raw := jstrToGo(env, configJson)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return goToJstr(env, err.Error())
		}
	}
	if err := gobridge.GlobalManager().Start(int(tunFd), int(mtu), cfg); err != nil {
		return goToJstr(env, err.Error())
	}
	return goToJstr(env, "")
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeStop
func Java_com_netmerge_vpn_core_GoBridge_nativeStop(env *C.JNIEnv, cls C.jclass) {
	gobridge.GlobalManager().Stop()
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeUpdateNetworks
func Java_com_netmerge_vpn_core_GoBridge_nativeUpdateNetworks(env *C.JNIEnv, cls C.jclass, netsJson C.jstring) {
	var nets []gobridge.AndroidNetwork
	if raw := jstrToGo(env, netsJson); raw != "" {
		if err := json.Unmarshal([]byte(raw), &nets); err == nil {
			gobridge.GlobalManager().UpdateNetworks(nets)
		}
	}
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeUpdateConfig
func Java_com_netmerge_vpn_core_GoBridge_nativeUpdateConfig(env *C.JNIEnv, cls C.jclass, configJson C.jstring) C.jstring {
	var cfg gobridge.EngineConfig
	if raw := jstrToGo(env, configJson); raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return goToJstr(env, err.Error())
		}
	}
	if err := gobridge.GlobalManager().UpdateConfig(cfg); err != nil {
		return goToJstr(env, err.Error())
	}
	return goToJstr(env, "")
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeGetState
func Java_com_netmerge_vpn_core_GoBridge_nativeGetState(env *C.JNIEnv, cls C.jclass) C.jstring {
	st := gobridge.GlobalManager().SnapshotState()
	b, _ := json.Marshal(st)
	return goToJstr(env, string(b))
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeSpeedTest
func Java_com_netmerge_vpn_core_GoBridge_nativeSpeedTest(env *C.JNIEnv, cls C.jclass, action C.jstring, mode C.jstring) {
	_ = gobridge.GlobalManager().SpeedTest(jstrToGo(env, action), jstrToGo(env, mode))
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeParseInput
func Java_com_netmerge_vpn_core_GoBridge_nativeParseInput(env *C.JNIEnv, cls C.jclass, text C.jstring) C.jstring {
	return goToJstr(env, gobridge.ParseInputJSON(jstrToGo(env, text)))
}

//export Java_com_netmerge_vpn_core_GoBridge_nativeFetchSubscription
func Java_com_netmerge_vpn_core_GoBridge_nativeFetchSubscription(env *C.JNIEnv, cls C.jclass, subUrl C.jstring) C.jstring {
	nodes, err := gobridge.GlobalManager().FetchSubscription(jstrToGo(env, subUrl))
	res := struct {
		Nodes []gobridge.ParsedNode `json:"nodes"`
		Error string                `json:"error,omitempty"`
	}{Nodes: nodes}
	if err != nil {
		res.Error = err.Error()
	}
	b, _ := json.Marshal(res)
	return goToJstr(env, string(b))
}

//export Java_com_netmerge_vpn_core_GoBridge_nativePingNode
func Java_com_netmerge_vpn_core_GoBridge_nativePingNode(env *C.JNIEnv, cls C.jclass, rawUri C.jstring) C.jint {
	return C.jint(gobridge.GlobalManager().PingNode(jstrToGo(env, rawUri)))
}

func main() {}
