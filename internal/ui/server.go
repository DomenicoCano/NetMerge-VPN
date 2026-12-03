package ui

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"net-merge/internal/vpn"
)

//go:embed web/*
var webFS embed.FS

// AdapterView is one physical network interface card as shown in the dashboard.
type AdapterView struct {
	Name       string  `json:"name"`
	Alias      string  `json:"alias,omitempty"`
	Kind       string  `json:"kind"`
	ISP        string  `json:"isp,omitempty"`
	IP         string  `json:"ip,omitempty"`
	IP6        string  `json:"ip6,omitempty"`
	State      string  `json:"state"`
	State6     string  `json:"state6"`
	Enabled    bool    `json:"enabled"`
	DownMbps   float64 `json:"down_mbps"`
	UpMbps     float64 `json:"up_mbps"`
	RelayMbps  float64 `json:"relay_mbps"`
	Active     int64   `json:"active"`
	Total      int64   `json:"total"`
	Failed     int64   `json:"failed"`
	Weight     float64 `json:"weight"`
	WeightPct  int     `json:"weight_pct"`
	LimitMbps  float64 `json:"limit_mbps"`
	Phone      bool    `json:"phone"`
	CoolMbps   float64 `json:"cool_mbps"`
	PingMs     float64 `json:"ping_ms"`
	TotalBytes int64   `json:"total_bytes"`
	DataCapGB  float64 `json:"data_cap_gb"`
	CapReached bool    `json:"cap_reached"`
}

// DashboardState is the complete live JSON payload streamed to the UI every second.
type DashboardState struct {
	Version       string           `json:"version"`
	Merging       bool             `json:"merging"`
	AutoPaused    bool             `json:"auto_paused"`
	LastError     string           `json:"last_error,omitempty"`
	TotalDownMbps float64          `json:"total_down_mbps"`
	TotalUpMbps   float64          `json:"total_up_mbps"`
	Adapters      []AdapterView    `json:"adapters"`
	VPN           vpn.Status       `json:"vpn"`
	VPNTraffic    vpn.TrafficStats `json:"vpn_traffic"`
	VPNMode       string           `json:"vpn_mode"`
	VPNSocksAddr  string           `json:"vpn_socks_addr"`
	KillSwitch    bool             `json:"kill_switch"`
	BypassList    []string         `json:"bypass_list"`
	Strategy      string           `json:"strategy"`
	SpeedTest     SpeedTestStatus  `json:"speed_test"`
	GameMode      bool             `json:"game_mode"`
	AutoPause     bool             `json:"auto_pause"`
	PhoneCooling  bool             `json:"phone_cooling"`
	Autostart     bool             `json:"autostart"`
	ShowSpeed     bool             `json:"show_speed"`
	LookupISP     bool             `json:"lookup_isp"`
	V6Mode        string           `json:"v6_mode"`
	Logs          []string         `json:"logs,omitempty"`
}

type AdapterAction struct {
	Name      string  `json:"name"`
	Action    string  `json:"action"` // "enable", "disable", "limit", "alias", "phone", "datacap"
	LimitMbps float64 `json:"limit_mbps"`
	DataCapGB float64 `json:"data_cap_gb"`
	Alias     string  `json:"alias"`
	Phone     bool    `json:"phone"`
}

type BypassAction struct {
	Action string `json:"action"` // "add", "remove", "preset"
	Exe    string `json:"exe"`
	Preset string `json:"preset"`
}

type SettingsAction struct {
	Key     string `json:"key"`
	BoolVal bool   `json:"bool_val"`
	StrVal  string `json:"str_val"`
}

type VPNConfigAction struct {
	Mode       string `json:"mode"`
	SocksAddr  string `json:"socks_addr"`
	KillSwitch bool   `json:"kill_switch"`
}

// Controller connects the web UI server to the running net-merge engine and tray.
type Controller interface {
	SnapshotState() DashboardState
	SetMerging(on bool) error
	SetVPNConfig(req VPNConfigAction) error
	SetAdapterConfig(req AdapterAction) error
	SetBypass(req BypassAction) error
	SetSettings(req SettingsAction) error
	RunSpeedTest(action, mode string) error
	CleanupRoutes() error
	QuitApp()
}

// Server serves the embedded Russian dashboard and authenticated SSE/JSON endpoints on loopback.
type Server struct {
	ctrl  Controller
	token string
	ln    net.Listener
	srv   *http.Server
	url   string

	subMu sync.Mutex
	subs  map[chan struct{}]struct{}
}

func NewServer(ctrl Controller) (*Server, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	tok := hex.EncodeToString(raw[:])

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	subFS, err := fs.Sub(webFS, "web")
	if err != nil {
		ln.Close()
		return nil, err
	}

	s := &Server{
		ctrl:  ctrl,
		token: tok,
		ln:    ln,
		url:   "http://" + ln.Addr().String() + "/?token=" + tok,
		subs:  make(map[chan struct{}]struct{}),
	}

	mux := http.NewServeMux()
	fileSrv := http.FileServer(http.FS(subFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			if q := r.URL.Query().Get("token"); q != "" && s.validToken(q) {
				http.SetCookie(w, &http.Cookie{
					Name:     "nm_token",
					Value:    s.token,
					Path:     "/",
					HttpOnly: true,
					SameSite: http.SameSiteStrictMode,
				})
			} else if !s.authorized(r) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		fileSrv.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/state", s.withAuth(s.handleState))
	mux.HandleFunc("/api/events", s.withAuth(s.handleEvents))
	mux.HandleFunc("/api/processes", s.withAuth(s.handleProcesses))
	mux.HandleFunc("/api/toggle", s.withAuth(s.handleToggle))
	mux.HandleFunc("/api/vpn", s.withAuth(s.handleVPN))
	mux.HandleFunc("/api/adapter", s.withAuth(s.handleAdapter))
	mux.HandleFunc("/api/bypass", s.withAuth(s.handleBypass))
	mux.HandleFunc("/api/settings", s.withAuth(s.handleSettings))
	mux.HandleFunc("/api/speedtest", s.withAuth(s.handleSpeedTest))
	mux.HandleFunc("/api/cleanup", s.withAuth(s.handleCleanup))
	mux.HandleFunc("/api/quit", s.withAuth(s.handleQuit))

	s.srv = &http.Server{Handler: mux}
	go s.srv.Serve(ln)
	return s, nil
}

func (s *Server) URL() string   { return s.url }
func (s *Server) Token() string { return s.token }

func (s *Server) Close() error {
	if s.srv != nil {
		return s.srv.Close()
	}
	return nil
}

// Notify wakes all SSE subscribers immediately after a user-driven state change.
func (s *Server) Notify() {
	s.subMu.Lock()
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.subMu.Unlock()
}

func (s *Server) validToken(candidate string) bool {
	if len(candidate) != len(s.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(s.token)) == 1
}

func (s *Server) authorized(r *http.Request) bool {
	if s.validToken(r.Header.Get("X-NM-Token")) {
		return true
	}
	if s.validToken(r.URL.Query().Get("token")) {
		return true
	}
	if c, err := r.Cookie("nm_token"); err == nil && s.validToken(c.Value) {
		return true
	}
	return false
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(dst)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.ctrl.SnapshotState())
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan struct{}, 2)
	s.subMu.Lock()
	s.subs[ch] = struct{}{}
	s.subMu.Unlock()
	defer func() {
		s.subMu.Lock()
		delete(s.subs, ch)
		s.subMu.Unlock()
	}()

	push := func() bool {
		b, err := json.Marshal(s.ctrl.SnapshotState())
		if err != nil {
			return true
		}
		if _, err := w.Write([]byte("data: " + string(b) + "\n\n")); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !push() {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if !push() {
				return
			}
		case <-tick.C:
			if !push() {
				return
			}
		}
	}
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, vpn.ListRunningApps())
}

func (s *Server) handleToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.ctrl.SetMerging(req.On); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.Notify()
	writeJSON(w, http.StatusOK, s.ctrl.SnapshotState())
}

func (s *Server) handleVPN(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req VPNConfigAction
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req.SocksAddr = strings.TrimSpace(req.SocksAddr)
	if err := s.ctrl.SetVPNConfig(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.Notify()
	writeJSON(w, http.StatusOK, s.ctrl.SnapshotState())
}

func (s *Server) handleAdapter(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req AdapterAction
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.ctrl.SetAdapterConfig(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.Notify()
	writeJSON(w, http.StatusOK, s.ctrl.SnapshotState())
}

func (s *Server) handleBypass(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req BypassAction
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.ctrl.SetBypass(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.Notify()
	writeJSON(w, http.StatusOK, s.ctrl.SnapshotState())
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req SettingsAction
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.ctrl.SetSettings(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.Notify()
	writeJSON(w, http.StatusOK, s.ctrl.SnapshotState())
}

func (s *Server) handleSpeedTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action string `json:"action"`
		Mode   string `json:"mode"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.ctrl.RunSpeedTest(req.Action, req.Mode); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.Notify()
	writeJSON(w, http.StatusOK, s.ctrl.SnapshotState())
}

func (s *Server) handleCleanup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.ctrl.CleanupRoutes(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.Notify()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	go s.ctrl.QuitApp()
}

// PresetExes returns well-known executable groups for 1-click split-tunnel bypass.
func PresetExes(name string) []string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "steam":
		return []string{"steam.exe", "steamservice.exe", "steamwebhelper.exe"}
	case "torrents":
		return []string{"qbittorrent.exe", "utorrent.exe", "transmission-qt.exe", "aria2c.exe"}
	case "epic":
		return []string{"epicgameslauncher.exe", "unrealcefsubprocess.exe"}
	case "battlenet":
		return []string{"battle.net.exe", "agent.exe", "eadesktop.exe", "eabackgroundservice.exe"}
	}
	return nil
}
