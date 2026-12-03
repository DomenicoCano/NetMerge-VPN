//go:build windows

package vpn

import "testing"

func TestDetectRunsCleanly(t *testing.T) {
	st := Detect("", 0)
	t.Logf("Detect: detected=%v app=%q socks=%q verified=%v sysProxy=%v(%s) conflict=%q",
		st.Detected, st.AppName, st.SocksAddr, st.SocksVerified, st.SysProxyEnabled, st.SysProxyAddr, st.ConflictWarning)
	if st.Detected && st.SocksAddr != "" && !st.SocksVerified {
		t.Errorf("SocksAddr %q returned without verification", st.SocksAddr)
	}
}
