package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

type fakeCtrl struct {
	state DashboardState
	last  BypassAction
}

func (f *fakeCtrl) SnapshotState() DashboardState       { return f.state }
func (f *fakeCtrl) SetMerging(on bool) error          { f.state.Merging = on; return nil }
func (f *fakeCtrl) SetVPNConfig(VPNConfigAction) error { return nil }
func (f *fakeCtrl) SetAdapterConfig(AdapterAction) error { return nil }
func (f *fakeCtrl) SetBypass(req BypassAction) error  { f.last = req; return nil }
func (f *fakeCtrl) SetSettings(SettingsAction) error  { return nil }
func (f *fakeCtrl) RunSpeedTest(string, string) error { return nil }
func (f *fakeCtrl) CleanupRoutes() error              { return nil }
func (f *fakeCtrl) QuitApp()                          {}

func TestServerAuthAndEndpoints(t *testing.T) {
	ctrl := &fakeCtrl{state: DashboardState{Version: "v1.0.0", Merging: true}}
	srv, err := NewServer(ctrl)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	base := "http://" + srv.ln.Addr().String()

	// Unauthorized without token
	resp, err := http.Get(base + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/state without token: got %d, want 401", resp.StatusCode)
	}

	// Authorized with header
	req, _ := http.NewRequest(http.MethodGet, base+"/api/state", nil)
	req.Header.Set("X-NM-Token", srv.Token())
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var st DashboardState
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !st.Merging || st.Version != "v1.0.0" {
		t.Fatalf("unexpected state: %+v", st)
	}

	// POST /api/bypass
	body, _ := json.Marshal(BypassAction{Action: "preset", Preset: "steam"})
	req, _ = http.NewRequest(http.MethodPost, base+"/api/bypass", bytes.NewReader(body))
	req.Header.Set("X-NM-Token", srv.Token())
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || ctrl.last.Preset != "steam" {
		t.Fatalf("POST /api/bypass failed: status=%d last=%+v", resp.StatusCode, ctrl.last)
	}
}
