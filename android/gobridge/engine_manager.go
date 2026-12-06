package gobridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"github.com/xjasonlyu/tun2socks/v2/core/device/fdbased"
	"github.com/xjasonlyu/tun2socks/v2/core/option"
	tlog "github.com/xjasonlyu/tun2socks/v2/log"
	"github.com/xjasonlyu/tun2socks/v2/proxy/reject"
	"github.com/xjasonlyu/tun2socks/v2/tunnel"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"net-merge/internal/engine"
	"net-merge/internal/nics"
	"net-merge/internal/tun"
	"net-merge/internal/ui"
	"net-merge/internal/vpn"
)

// AndroidNetwork describes a live physical interface passed down from Android ConnectivityManager.
type AndroidNetwork struct {
	Name      string   `json:"name"`
	Alias     string   `json:"alias"`
	Kind      string   `json:"kind"` // "wifi", "phone", "ethernet"
	Carrier   string   `json:"carrier"`
	NetHandle uint64   `json:"net_handle"`
	IPv4      string   `json:"ipv4"`
	IPv6      string   `json:"ipv6"`
	DNS       []string `json:"dns"`
	Phone     bool     `json:"phone"`
}

// EngineConfig carries all user settings synced from Kotlin SharedPreferences.
type EngineConfig struct {
	Merging      bool               `json:"merging"`
	VPNEnabled   bool               `json:"vpn_enabled"`
	VPNNodeRaw   string             `json:"vpn_node_raw"`
	VPNExternal  string             `json:"vpn_external_socks"`
	KillSwitch   bool               `json:"kill_switch"`
	Strategy     string             `json:"strategy"`
	GameMode     bool               `json:"game_mode"`
	V6Mode       string             `json:"v6_mode"`
	BypassUIDs   []int              `json:"bypass_uids"`
	DisabledNICs []string           `json:"disabled_nics"`
	LimitsMbps   map[string]float64 `json:"limits_mbps"`
	DataCapsGB   map[string]float64 `json:"data_caps_gb"`
}

// EngineState is the JSON snapshot polled once per second by Android UI & foreground notification.
type EngineState struct {
	Running       bool                `json:"running"`
	Merging       bool                `json:"merging"`
	VPNEnabled    bool                `json:"vpn_enabled"`
	VPNActive     bool                `json:"vpn_active"`
	VPNStatusText string              `json:"vpn_status_text"`
	LastError     string              `json:"last_error,omitempty"`
	TotalDownMbps float64             `json:"total_down_mbps"`
	TotalUpMbps   float64             `json:"total_up_mbps"`
	VPNTraffic    vpn.TrafficStats    `json:"vpn_traffic"`
	Strategy      string              `json:"strategy"`
	Adapters      []ui.AdapterView    `json:"adapters"`
	SpeedTest     ui.SpeedTestStatus  `json:"speed_test"`
}

var (
	globalMgr  = NewEngineManager()
	resolveUID func(proto int, srcIP string, srcPort int, dstIP string, dstPort int) int
)

// GlobalManager returns the singleton Android EngineManager.
func GlobalManager() *EngineManager { return globalMgr }

// SetOwnerUIDResolver hooks ConnectivityManager.getConnectionOwnerUid from JNI.
func SetOwnerUIDResolver(fn func(proto int, srcIP string, srcPort int, dstIP string, dstPort int) int) {
	resolveUID = fn
}

type EngineManager struct {
	mu      sync.Mutex
	running bool
	stopCh  chan struct{}

	sched   *engine.Scheduler
	bal     *engine.Balancer
	router  *vpn.Router
	xray    *XrayRunner
	st      *ui.SpeedTester
	dev     device.Device
	stk     *stack.Stack
	cfg     EngineConfig
	lastErr string

	rawNets     []AndroidNetwork
	netMeta     map[string]AndroidNetwork
	disabledSet map[string]bool
	bypassUIDs  map[int]bool
	activeXray  string // last raw config successfully started

	lastSnapTime time.Time
	totalDown    atomic.Int64 // scaled *1000 Mbps
	totalUp      atomic.Int64
}

func NewEngineManager() *EngineManager {
	sched := engine.NewScheduler(nil)
	sched.SetAuto(true)
	bal := engine.NewBalancer(sched)
	setXrayBalancer(bal)

	router := vpn.NewRouter(bal, vpn.Config{Mode: vpn.ModeDirect})
	m := &EngineManager{
		sched:       sched,
		bal:         bal,
		router:      router,
		xray:        &XrayRunner{},
		st:          ui.NewSpeedTester(bal, sched, func() string { return router.Status().SocksAddr }),
		netMeta:     map[string]AndroidNetwork{},
		disabledSet: map[string]bool{},
		bypassUIDs:  map[int]bool{},
	}
	router.ShouldBypassFlow = m.shouldBypassByUID
	return m
}

func (m *EngineManager) shouldBypassByUID(proto string, srcIP netip.Addr, srcPort uint16, dstIP netip.Addr, dstPort uint16) bool {
	if resolveUID == nil {
		return false
	}
	m.mu.Lock()
	hasBypass := len(m.bypassUIDs) > 0
	m.mu.Unlock()
	if !hasBypass {
		return false
	}
	pNum := 6 // IPPROTO_TCP
	if proto == "udp" {
		pNum = 17 // IPPROTO_UDP
	}
	uid := resolveUID(pNum, srcIP.String(), int(srcPort), dstIP.String(), int(dstPort))
	if uid < 0 {
		return false
	}
	m.mu.Lock()
	bypass := m.bypassUIDs[uid]
	m.mu.Unlock()
	return bypass
}

func (m *EngineManager) Start(tunFd int, mtu int, cfg EngineConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running {
		m.stopLocked()
	}

	if lvl, e := tlog.ParseLevel("error"); e == nil {
		tlog.SetLogger(tlog.Must(tlog.NewLeveled(lvl)))
	}
	if mtu <= 0 {
		mtu = 1500
	}
	tunnel.T().SetUDPTimeout(30 * time.Second)
	tunnel.T().SetProxy(m.router)

	dev, err := fdbased.Open(strconv.Itoa(tunFd), uint32(mtu), 0)
	if err != nil {
		return fmt.Errorf("open android tun fd %d: %w", tunFd, err)
	}
	stk, err := core.CreateStack(&core.Config{
		LinkEndpoint:     dev,
		TransportHandler: tunnel.T(),
		Options:          []option.Option{option.WithTCPModerateReceiveBuffer(true)},
	})
	if err != nil {
		dev.Close()
		return fmt.Errorf("create gvisor stack: %w", err)
	}
	tun.InstallForwarders(stk, m.bal.V6Allowed)

	m.dev = dev
	m.stk = stk
	m.running = true
	m.stopCh = make(chan struct{})
	m.lastSnapTime = time.Now()
	m.lastErr = ""

	if err := m.applyConfigLocked(cfg); err != nil {
		m.lastErr = err.Error()
	}

	stop := m.stopCh
	go m.sched.RunProbes(stop)
	go m.tickLoop(stop)
	return nil
}

func (m *EngineManager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *EngineManager) stopLocked() {
	if !m.running && m.dev == nil && m.stk == nil {
		m.xray.Stop()
		return
	}
	m.running = false
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
	m.st.Stop()
	tunnel.T().SetProxy(&reject.Reject{})
	if m.dev != nil {
		m.dev.Close()
		m.dev = nil
	}
	if m.stk != nil {
		done := make(chan struct{})
		stk := m.stk
		m.stk = nil
		go func() {
			stk.Close()
			stk.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	m.xray.Stop()
	m.activeXray = ""
}

func (m *EngineManager) tickLoop(stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			dt := now.Sub(last)
			last = now
			m.sched.Tick(dt)
			m.router.Tick(dt)
		}
	}
}

func (m *EngineManager) UpdateNetworks(nets []AndroidNetwork) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rawNets = append([]AndroidNetwork(nil), nets...)
	m.netMeta = make(map[string]AndroidNetwork, len(nets))
	for _, n := range nets {
		m.netMeta[n.Name] = n
	}
	m.syncSchedulerLocked()
}

func (m *EngineManager) syncSchedulerLocked() {
	var list []nics.Nic
	for _, n := range m.rawNets {
		if m.disabledSet[n.Name] {
			continue
		}
		var ip4, ip6 stdnet.IP
		if n.IPv4 != "" {
			ip4 = stdnet.ParseIP(n.IPv4).To4()
		}
		if n.IPv6 != "" {
			ip6 = stdnet.ParseIP(n.IPv6)
			if ip6 != nil && ip6.To4() != nil {
				ip6 = nil
			}
		}
		if ip4 == nil && ip6 == nil {
			continue
		}
		list = append(list, nics.Nic{
			Name:      n.Name,
			NetHandle: n.NetHandle,
			DNS:       append([]string(nil), n.DNS...),
			IP:        ip4,
			IP6:       ip6,
			Weight:    1,
			Phone:     n.Phone,
		})
	}
	m.sched.Update(list)
}

// UpdateConfig hot-applies VPN ON/OFF mode, selected Xray server, strategy, limits, and UID bypasses
// without restarting VpnService.
func (m *EngineManager) UpdateConfig(cfg EngineConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyConfigLocked(cfg)
}

func (m *EngineManager) applyConfigLocked(cfg EngineConfig) error {
	m.cfg = cfg

	m.disabledSet = map[string]bool{}
	for _, name := range cfg.DisabledNICs {
		m.disabledSet[name] = true
	}
	m.bypassUIDs = map[int]bool{}
	for _, uid := range cfg.BypassUIDs {
		if uid > 0 {
			m.bypassUIDs[uid] = true
		}
	}

	m.sched.SetStrategy(cfg.Strategy)
	m.sched.SetGameMode(cfg.GameMode)
	if cfg.LimitsMbps != nil {
		m.sched.SetLimits(cfg.LimitsMbps)
	}
	if cfg.DataCapsGB != nil {
		m.sched.SetDataCaps(cfg.DataCapsGB)
	}
	if vm, ok := engine.ParseV6Mode(cfg.V6Mode); ok {
		m.bal.SetV6Mode(vm)
	}
	m.syncSchedulerLocked()

	if !cfg.VPNEnabled {
		m.xray.Stop()
		m.activeXray = ""
		m.lastErr = ""
		m.router.SetStatus(vpn.Status{})
		m.router.SetConfig(vpn.Config{Mode: vpn.ModeDirect})
		return nil
	}

	// VPNEnabled == true
	socksAddr := strings.TrimSpace(cfg.VPNExternal)
	if socksAddr == "" {
		raw := strings.TrimSpace(cfg.VPNNodeRaw)
		if raw == "" {
			m.xray.Stop()
			m.activeXray = ""
			m.router.SetStatus(vpn.Status{})
			m.router.SetConfig(vpn.Config{
				Mode:       vpn.ModeVPNProtected,
				KillSwitch: cfg.KillSwitch,
			})
			err := errors.New("не выбран VPN-ключ или подписка")
			m.lastErr = err.Error()
			return err
		}
		if m.xray.SocksAddr() == "" || m.activeXray != raw {
			addr, err := m.xray.Start(raw)
			if err != nil {
				m.xray.Stop()
				m.activeXray = ""
				m.router.SetStatus(vpn.Status{})
				m.router.SetConfig(vpn.Config{
					Mode:       vpn.ModeVPNProtected,
					KillSwitch: cfg.KillSwitch,
				})
				m.lastErr = err.Error()
				return err
			}
			m.activeXray = raw
			socksAddr = addr
		} else {
			socksAddr = m.xray.SocksAddr()
		}
	} else {
		m.xray.Stop()
		m.activeXray = ""
	}

	m.lastErr = ""
	m.router.SetStatus(vpn.Status{
		Detected:      true,
		AppName:       "Xray Core",
		SocksAddr:     socksAddr,
		SocksVerified: true,
	})
	m.router.SetConfig(vpn.Config{
		Mode:       vpn.ModeVPNProtected,
		SocksAddr:  socksAddr,
		KillSwitch: cfg.KillSwitch,
	})
	return nil
}

func (m *EngineManager) SnapshotState() EngineState {
	m.mu.Lock()
	running := m.running
	cfg := m.cfg
	lastErr := m.lastErr
	meta := make(map[string]AndroidNetwork, len(m.netMeta))
	for k, v := range m.netMeta {
		meta[k] = v
	}
	disabled := make(map[string]bool, len(m.disabledSet))
	for k, v := range m.disabledSet {
		disabled[k] = v
	}
	m.mu.Unlock()

	stats := m.sched.Snapshot()
	var totalDown, totalUp float64
	var sumWeights float64
	for _, st := range stats {
		if st.Present {
			sumWeights += st.Weight
			totalDown += st.RateIn * 8 / 1e6
			totalUp += st.RateOut * 8 / 1e6
		}
	}

	adapters := make([]ui.AdapterView, 0, len(stats))
	for _, st := range stats {
		nMeta := meta[st.Name]
		pct := 0
		if st.Present && sumWeights > 0 {
			pct = int(st.Weight * 100 / sumWeights)
		}
		adapters = append(adapters, ui.AdapterView{
			Name:       st.Name,
			Alias:      nMeta.Alias,
			Kind:       nMeta.Kind,
			ISP:        nMeta.Carrier,
			IP:         st.IP,
			IP6:        st.IP6,
			State:      st.State,
			State6:     st.State6,
			Enabled:    !disabled[st.Name],
			DownMbps:   st.RateIn * 8 / 1e6,
			UpMbps:     st.RateOut * 8 / 1e6,
			Active:     st.Active,
			Total:      st.Total,
			Failed:     st.Failed,
			Weight:     st.Weight,
			WeightPct:  pct,
			LimitMbps:  st.LimitMbps,
			Phone:      st.Phone,
			CoolMbps:   st.CoolMbps,
			PingMs:     st.PingMs,
			TotalBytes: st.TotalLinkBytes,
			DataCapGB:  st.DataCapGB,
			CapReached: st.CapReached,
		})
	}

	vpnText := "Выключен (прямое суммирование)"
	vpnActive := false
	if cfg.VPNEnabled {
		rst := m.router.Status()
		if rst.SocksVerified {
			vpnText = "Активен · " + rst.AppName
			vpnActive = true
		} else {
			vpnText = "Ожидание сервера"
		}
	}

	return EngineState{
		Running:       running,
		Merging:       running,
		VPNEnabled:    cfg.VPNEnabled,
		VPNActive:     vpnActive,
		VPNStatusText: vpnText,
		LastError:     lastErr,
		TotalDownMbps: totalDown,
		TotalUpMbps:   totalUp,
		VPNTraffic:    m.router.Stats(),
		Strategy:      m.sched.Strategy(),
		Adapters:      adapters,
		SpeedTest:     m.st.Status(),
	}
}

func (m *EngineManager) SpeedTest(action, mode string) error {
	if strings.EqualFold(action, "stop") {
		m.st.Stop()
		return nil
	}
	return m.st.Start(mode)
}

func (m *EngineManager) FetchSubscription(subURL string) ([]ParsedNode, error) {
	subURL = strings.TrimSpace(subURL)
	if !strings.HasPrefix(strings.ToLower(subURL), "http://") && !strings.HasPrefix(strings.ToLower(subURL), "https://") {
		return nil, errors.New("ссылка подписки должна начинаться с https:// или http://")
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (stdnet.Conn, error) {
				host, portStr, err := stdnet.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				port, _ := strconv.Atoi(portStr)
				if m.bal.S.UsableCount(engine.Fam4) > 0 || m.bal.S.UsableCount(engine.Fam6) > 0 {
					if c, derr := m.bal.DialPinned(ctx, host, port); derr == nil {
						return c, nil
					}
				}
				d := stdnet.Dialer{Timeout: 8 * time.Second, Control: nics.ForceHandleEgress(0, 0, false)}
				return d.DialContext(ctx, network, addr)
			},
		},
	}

	req, err := http.NewRequest(http.MethodGet, subURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NetMergeVPN/1.1 (Happ-Compatible; v2rayN)")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ошибка загрузки подписки: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("сервер подписки вернул код %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return ParseShareInput(string(body))
}

func (m *EngineManager) PingNode(rawURI string) int {
	n, err := ParseNodeURI(rawURI)
	if err != nil || n.Host == "" || n.Port <= 0 {
		return -1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	start := time.Now()
	var c stdnet.Conn
	if m.bal.S.UsableCount(engine.Fam4) > 0 || m.bal.S.UsableCount(engine.Fam6) > 0 {
		c, err = m.bal.DialPinned(ctx, n.Host, n.Port)
	} else {
		d := stdnet.Dialer{Timeout: 2500 * time.Millisecond, Control: nics.ForceHandleEgress(0, 0, false)}
		c, err = d.DialContext(ctx, "tcp", stdnet.JoinHostPort(n.Host, strconv.Itoa(n.Port)))
	}
	if err != nil {
		return -1
	}
	_ = c.Close()
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms
}

// ParseInputJSON is used by Kotlin UI to parse clipboard or subscription text safely.
func ParseInputJSON(text string) string {
	nodes, err := ParseShareInput(text)
	res := struct {
		Nodes []ParsedNode `json:"nodes"`
		Error string       `json:"error,omitempty"`
	}{Nodes: nodes}
	if err != nil {
		res.Error = err.Error()
	}
	b, _ := json.Marshal(res)
	return string(b)
}
