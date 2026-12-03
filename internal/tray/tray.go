// Package tray is the notification-area icon: green/grey for on/off, live speeds on hover, and
// a menu to pause, change the IPv6 mode, start at sign-in or quit.
package tray

import (
	"fmt"
	"math"
	"net"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"fyne.io/systray"

	"net-merge/internal/engine"
	"net-merge/internal/icon"
	"net-merge/internal/logx"
	"net-merge/internal/nics"
	"net-merge/internal/platform"
	"net-merge/internal/provider"
	"net-merge/internal/state"
	"net-merge/internal/tun"
	"net-merge/internal/ui"
	"net-merge/internal/vpn"
)

const trayRows = 4 // adapters shown in the menu; extra rows stay hidden

// Config configures the tray and integrated WebView2 dashboard.
type Config struct {
	Tun         *tun.Tun
	Sched       *engine.Scheduler
	Bal         *engine.Balancer
	Router      *vpn.Router
	LogBuf      *ui.LogBuffer
	StateDir    string
	Version     string
	StartOn     bool
	AutoPause   bool
	Minimized   bool
	Ready       chan struct{}
	DiscoverAll func() ([]nics.Nic, error)
	Rescan      func()
}

// Run shows the tray icon and blocks until Quit, and closes ready once the icon exists. With
// startOn it merges as soon as it can (at once, or, with autoPause, once two connections work).
func Run(t *tun.Tun, sched *engine.Scheduler, bal *engine.Balancer, stateDir, version string, startOn, autoPause bool, ready chan struct{}) {
	RunWithUI(Config{
		Tun: t, Sched: sched, Bal: bal, StateDir: stateDir, Version: version,
		StartOn: startOn, AutoPause: autoPause, Minimized: true, Ready: ready,
	})
}

// RunWithUI starts the tray icon alongside the local dashboard API server and WebView2 window.
func RunWithUI(cfg Config) {
	u := &trayUI{
		tun: cfg.Tun, sched: cfg.Sched, bal: cfg.Bal, router: cfg.Router, logBuf: cfg.LogBuf,
		stateDir: cfg.StateDir, version: cfg.Version, startOn: cfg.StartOn, minimized: cfg.Minimized,
		iconOn: icon.Tray(true), iconOff: icon.Tray(false), ready: cfg.Ready,
		discoverAll: cfg.DiscoverAll, rescan: cfg.Rescan,
		actions: make(chan func(), 16),
	}
	u.ap.enabled = cfg.AutoPause
	u.providers = provider.New()
	defer uiCloseProviders(u.providers)

	if u.router != nil {
		u.speedTest = ui.NewSpeedTester(u.bal, u.sched, func() string {
			cfg := u.router.Config()
			if cfg.SocksAddr != "" && cfg.SocksAddr != "auto" {
				return cfg.SocksAddr
			}
			return u.router.Status().SocksAddr
		})
		srv, err := ui.NewServer(u)
		if err != nil {
			logx.Printf("warning: dashboard server failed: %v\n", err)
		} else {
			u.uiSrv = srv
			defer srv.Close()
		}
	}

	exit := func() { removeTraySpeed(); cfg.Tun.Close(); state.Clear(cfg.StateDir) }
	systray.Run(u.onReady, exit)
	exit() // macOS's Run returns on Quit without calling onExit; both are idempotent
}

func uiCloseProviders(p *provider.Resolver) {
	if p != nil {
		p.Close()
	}
}

type trayUI struct {
	mu          sync.RWMutex
	tun         *tun.Tun
	bal         *engine.Balancer
	sched       *engine.Scheduler
	router      *vpn.Router
	logBuf      *ui.LogBuffer
	uiSrv       *ui.Server
	speedTest   *ui.SpeedTester
	stateDir    string
	version     string
	startOn     bool
	minimized   bool
	iconOn      []byte
	iconOff     []byte
	ready       chan struct{} // closed once the tray icon exists
	discoverAll func() ([]nics.Nic, error)
	rescan      func()
	actions     chan func()

	ap autoPauser

	limitClicks chan limitClick
	rowNames    [trayRows]string
	limitUnlim  [trayRows]*menuItem
	limitPreset [trayRows][]*menuItem

	openItem, vpnItem                                *menuItem
	header, toggleItem, v6Item, autoItem, signInItem *menuItem
	coolItem, gameItem                               *menuItem
	versionItem                                      *menuItem
	updatesItem                                      *menuItem
	speedItem                                        *menuItem // macOS and Windows, else nil
	showSpeed                                        bool
	lastSpeed                                        string
	lastVPNText                                      string
	lastVPNPoll                                      time.Time
	vpnStatus                                        vpn.Status
	checkUpdates, updateShown                        atomic.Bool
	recheck                                          chan struct{}
	newRelease                                       chan string // from watchUpdates to the menu loop
	rows                                             []*menuItem
	lastOn                                           *bool
	lastHeader                                       string
	lastTip                                          string
	lastRows                                         [trayRows]string
	lastErr                                          string
	busyUntil                                        time.Time
	ispItem                                          *menuItem
	prefs                                            state.TrayPreferences
	providers                                        *provider.Resolver
	adaptersKey                                      string
	adapters                                         []nics.Nic
	kinds                                            map[string]nics.Kind
	lastKinds                                        [trayRows]nics.Kind
}

func (u *trayUI) setupMenu() *menuItem {
	var err error
	u.prefs, err = state.LoadTrayPreferences(u.stateDir)
	if err != nil {
		logx.Printf("warning: tray preferences: %v\n", err)
	}
	if u.ready != nil {
		close(u.ready)
	}
	systray.SetIcon(u.iconOff)
	systray.SetTooltip("NetMerge VPN")
	startMenu()
	u.header = addMenuItem("NetMerge VPN", "")
	u.header.Disable()
	if u.uiSrv != nil {
		u.openItem = addMenuItem("Открыть панель управления", "Открыть окно управления сетями, VPN и исключениями")
		u.vpnItem = addMenuItem("VPN: проверка...", "")
		u.vpnItem.Disable()
	}
	addSeparator()
	u.limitClicks = make(chan limitClick, trayRows)
	for i := 0; i < trayRows; i++ {
		r := addMenuItem("", "Нажмите, чтобы ограничить скорость адаптера")
		setAdapterIcon(r, nics.Unknown)
		u.rows = append(u.rows, r)
		addLimit := func(mbitPerSec float64, title string) *menuItem {
			it := r.AddSubMenuItemCheckbox(title, limitTip(mbitPerSec), false)
			go func() {
				for range it.ClickedCh {
					u.limitClicks <- limitClick{row: i, mbitPerSec: mbitPerSec}
				}
			}()
			return it
		}
		u.limitUnlim[i] = addLimit(0, "Без лимита")
		for _, mbitPerSec := range limitPresets {
			u.limitPreset[i] = append(u.limitPreset[i], addLimit(mbitPerSec, limitText(mbitPerSec)))
		}
		r.Hide()
	}
	addSeparator()
	u.ispItem = addMenuItemCheckbox("Показывать провайдеров", "Определяет имя оператора через каждый адаптер.", u.prefs.LookupISP)
	u.v6Item = addMenuItemCheckbox("Использовать все адаптеры", "Отмечено: трафик направляется через IPv4 для равномерного распределения по всем сетям.", u.bal.V6Mode() == engine.V6Auto)
	u.gameItem = addMenuItemCheckbox("Игровой режим", "Определяет активные игры/голосовые UDP-потоки и не нагружает их загрузками.", u.sched.GameMode())
	u.autoItem = addMenuItemCheckbox("Авто-пауза", "Автоматически ставит объединение на паузу, если активна только одна сеть.", u.ap.enabled)
	u.coolItem = addMenuItemCheckbox("Беречь модем телефона", coolTip(u.sched.CoolRate()), u.sched.PhoneCooling())
	u.signInItem = addMenuItemCheckbox("Запускать с Windows", "Автозапуск в трей при входе в систему без запроса UAC.", platform.AutostartEnabled())
	settings, _ := state.LoadSettings(u.stateDir)
	u.recheck = make(chan struct{}, 1)
	u.newRelease = make(chan string)
	if u.router == nil {
		u.checkUpdates.Store(!settings.NoUpdateCheck)
		u.updatesItem = addMenuItemCheckbox("Check For Updates", "Asks GitHub for the newest release number at start and every 6 hours.", !settings.NoUpdateCheck)
	}
	u.showSpeed = !settings.HideSpeed
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		u.speedItem = addMenuItemCheckbox("Показывать скорость", "Отображает текущую скорость рядом с иконкой в трее.", u.showSpeed)
		setSymbol(u.speedItem, "speed")
	}
	u.toggleItem = addMenuItem("Включить суммирование", "")
	u.versionItem = addMenuItem(versionLabel(u.version), "NetMerge VPN Edition")
	quit := addMenuItem("Выход", "Остановить суммирование и закрыть программу")
	for it, name := range map[*menuItem]string{
		u.header: "speed", u.ispItem: "isp", u.v6Item: "globe", u.gameItem: "game",
		u.autoItem: "link", u.coolItem: "cool", u.signInItem: "person", u.toggleItem: "play",
		u.versionItem: "info", quit: "power",
	} {
		setSymbol(it, name)
	}
	if u.updatesItem != nil {
		setSymbol(u.updatesItem, "sync")
	}
	return quit
}

func (u *trayUI) openClicks() <-chan struct{} {
	if u.openItem == nil {
		return nil
	}
	return u.openItem.ClickedCh
}

func (u *trayUI) updateClicks() <-chan struct{} {
	if u.updatesItem == nil {
		return nil
	}
	return u.updatesItem.ClickedCh
}

func (u *trayUI) onReady() {
	quit := u.setupMenu()
	if u.updatesItem != nil {
		go u.watchUpdates()
	}

	if u.uiSrv != nil && !u.minimized {
		go func() {
			if err := ui.OpenWindow(u.uiSrv.URL()); err != nil {
				logx.Printf("warning: open dashboard: %v\n", err)
			}
		}()
	}

	go func() {
		u.ap.start(u.startOn)
		switch {
		case !u.startOn:
		case u.ap.enabled:
			if err := u.tun.Warm(); err != nil {
				logx.Printf("warning: %v\n", err)
			}
		default:
			u.turn(true)
		}
		lastTick := time.Now()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			u.refresh()
			select {
			case fn := <-u.actions:
				fn()
			case <-u.openClicks():
				if u.uiSrv != nil {
					go func() {
						if err := ui.OpenWindow(u.uiSrv.URL()); err != nil {
							logx.Printf("warning: open dashboard: %v\n", err)
						}
					}()
				}
			case <-u.ispItem.ClickedCh:
				u.toggleISP()
			case <-u.toggleItem.ClickedCh:
				u.manual(!u.tun.IsOn())
			case <-u.gameItem.ClickedCh:
				on := !u.gameItem.Checked()
				u.setGameMode(on)
			case <-u.autoItem.ClickedCh:
				on := !u.autoItem.Checked()
				u.setAutoPause(on)
			case <-u.signInItem.ClickedCh:
				on := !u.signInItem.Checked()
				u.setAutostart(on)
			case <-u.v6Item.ClickedCh:
				if u.v6Item.Checked() {
					u.setV6Mode("on")
				} else {
					u.setV6Mode("auto")
				}
			case <-u.coolItem.ClickedCh:
				on := !u.coolItem.Checked()
				u.setPhoneCooling(on)
			case <-u.speedClicks():
				on := !u.speedItem.Checked()
				u.setShowSpeed(on)
			case latest := <-u.newRelease:
				if u.checkUpdates.Load() {
					u.showUpdate(latest)
				}
			case <-u.updateClicks():
				on := !u.updatesItem.Checked()
				u.lastErr = ""
				if err := u.saveSetting(func(s *state.Settings) { s.NoUpdateCheck = !on }); err != nil {
					u.lastErr = "check for updates: " + err.Error()
					logx.Printf("error: %s\n", u.lastErr)
					continue
				}
				if on {
					u.updatesItem.Check()
				} else {
					u.updatesItem.Uncheck()
				}
				u.setUpdateCheck(on)
			case <-u.versionItem.ClickedCh:
				if u.uiSrv != nil {
					go ui.OpenWindow(u.uiSrv.URL())
				}
			case c := <-u.limitClicks:
				if c.name != "" {
					u.applyLimit(c.name, c.mbitPerSec)
				} else {
					u.applyLimit(u.rowNames[c.row], c.mbitPerSec)
				}
			case <-quit.ClickedCh:
				systray.Quit()
				return
			case now := <-tick.C:
				dt := now.Sub(lastTick)
				lastTick = now
				if u.router != nil {
					u.router.Tick(dt)
					if time.Since(u.lastVPNPoll) >= 2*time.Second {
						u.lastVPNPoll = now
						cfg := u.router.Config()
						st := vpn.Detect(cfg.SocksAddr, u.tun.Index())
						u.router.SetStatus(st)
						u.mu.Lock()
						u.vpnStatus = st
						u.mu.Unlock()
					}
				}
				if req, ok := state.TakeAlias(u.stateDir); ok {
					if err := state.SetAlias(u.stateDir, req.Adapter, req.Alias); err != nil {
						u.lastErr = "alias: " + err.Error()
					} else if p, err := state.LoadTrayPreferences(u.stateDir); err == nil {
						u.applyPrefs(p)
					}
				}
				if req, ok := state.TakeLimit(u.stateDir); ok {
					u.applyLimit(req.Adapter, req.Mbps)
				}
				if state.TakeMarker(u.stateDir, "show") && u.uiSrv != nil {
					go ui.OpenWindow(u.uiSrv.URL())
				}
				switch {
				case state.TakeMarker(u.stateDir, "quit"):
					systray.Quit()
					return
				case state.TakeMarker(u.stateDir, "off"):
					u.manual(false)
				case state.TakeMarker(u.stateDir, "on"):
					u.manual(true)
				}
				switch u.ap.tick(now, u.tun.IsOn(), u.usable(), u.movingFlows()) {
				case autoPause:
					u.turn(false)
				case autoResume:
					if u.turn(true); !u.tun.IsOn() {
						u.ap.resumeFailed()
					}
				}
			}
		}
	}()
}

// manual is a switch by the user (menu or `net-merge on|off`), which pausing by itself must respect.
func (u *trayUI) manual(on bool) {
	u.ap.userSet(on, u.usable())
	u.turn(on)
}

// usable is how many connections reach the internet right now.
func (u *trayUI) usable() (n int) {
	for _, s := range u.sched.Snapshot() {
		if s.Present && (s.State == "up" || s.State6 == "up") {
			n++
		}
	}
	return n
}

// movingFlows is how many connections net-merge is relaying while data is really moving. Idle
// keep-alive connections are always open, so they don't count and don't hold back a pause.
func (u *trayUI) movingFlows() (n int64) {
	var rate float64
	for _, s := range u.sched.Snapshot() {
		if s.Present {
			n += s.Active
			rate += s.RateIn + s.RateOut
		}
	}
	if rate < quietRate {
		return 0
	}
	return n
}

func (u *trayUI) turn(on bool) {
	u.mu.Lock()
	u.lastErr = ""
	u.mu.Unlock()
	if !on {
		u.tun.Off()
		state.Clear(u.stateDir)
		return
	}
	u.setHeader("Включение...")
	if err := u.tun.On(); err != nil {
		u.mu.Lock()
		u.lastErr = err.Error()
		u.mu.Unlock()
		logx.Printf("error: %v\n", err)
	}
}

func (u *trayUI) setHeader(s string) {
	if s != u.lastHeader {
		u.header.SetTitle(s)
		u.lastHeader = s
	}
}

func (u *trayUI) refresh() {
	on := u.tun.IsOn()
	var live []engine.SlotStats
	for _, s := range u.sched.Snapshot() {
		if s.Present {
			live = append(live, s)
		}
	}
	u.refreshMenu(on, live)
}

func (u *trayUI) refreshMenu(on bool, live []engine.SlotStats) {
	u.refreshMetadata(live)
	if u.lastOn == nil || *u.lastOn != on {
		if on {
			systray.SetIcon(u.iconOn)
			u.toggleItem.SetTitle("Приостановить суммирование")
			setSymbol(u.toggleItem, "pause")
		} else {
			systray.SetIcon(u.iconOff)
			u.toggleItem.SetTitle("Включить суммирование")
			setSymbol(u.toggleItem, "play")
		}
		u.lastOn = &on
	}

	if u.vpnItem != nil {
		u.mu.RLock()
		vst := u.vpnStatus
		u.mu.RUnlock()
		vpnLine := "VPN: прямой режим"
		if u.router != nil && u.router.Config().Mode != vpn.ModeDirect {
			if vst.Detected && vst.SocksVerified {
				vpnLine = fmt.Sprintf("VPN: %s (%s) ✓", vst.AppName, vst.SocksAddr)
			} else if vst.Detected {
				vpnLine = fmt.Sprintf("VPN: %s (ожидание SOCKS5)", vst.AppName)
			} else {
				vpnLine = "VPN: не обнаружен"
			}
		}
		if vpnLine != u.lastVPNText {
			u.vpnItem.SetTitle(vpnLine)
			u.lastVPNText = vpnLine
		}
	}

	// Speeds are each adapter's real traffic from the OS's counters, i.e. every app (qBittorrent binds
	// to adapters directly and never passes through net-merge), and they are shown even when paused.
	var down, up float64
	for _, s := range live {
		down += s.LinkIn
		up += s.LinkOut
	}
	u.refreshSpeed(on, live)
	stWord := stateWord(on)
	if !on && u.ap.enabled && u.ap.waiting && !u.ap.manualOff {
		stWord = "Пауза: 1 сеть"
	}

	u.mu.RLock()
	lastErr := u.lastErr
	u.mu.RUnlock()
	if lastErr != "" {
		u.setHeader("Ошибка: " + shorten(lastErr, 70))
	} else {
		u.setHeader(fmt.Sprintf("%s  ·  ↓%s ↑%s Мбит/с", stWord, mbps(down), mbps(up)))
	}

	for i, r := range u.rows {
		if i >= len(live) {
			if u.lastRows[i] != "" {
				r.Hide()
				u.lastRows[i] = ""
				u.rowNames[i] = ""
				u.lastKinds[i] = ""
			}
			continue
		}
		s := live[i]
		u.rowNames[i] = s.Name
		isp := u.providers.Get(s.Name)
		txt := menuText(adapterRow(s, on, u.prefs.Aliases[s.Name], isp))
		if txt != u.lastRows[i] {
			r.SetTitle(txt)
			r.Show()
			u.lastRows[i] = txt
		}
		kind := u.kinds[s.Name]
		if kind == "" {
			kind = nics.Unknown
		}
		if kind != u.lastKinds[i] {
			setAdapterIcon(r, kind)
			u.lastKinds[i] = kind
		}
		u.showLimit(i, s.LimitMbps)
	}

	// Hover tooltip: one line per adapter, so speeds are visible without opening the menu.
	tipLive := append([]engine.SlotStats(nil), live...)
	for i := range tipLive {
		if alias := u.prefs.Aliases[tipLive[i].Name]; alias != "" {
			tipLive[i].Name = alias
		}
	}
	tip := trayTooltip(stWord, down, up, tipLive)
	if tip != u.lastTip {
		systray.SetTooltip(tip)
		u.lastTip = tip
	}
}

// refreshMetadata only enumerates hardware when the adapter/address set changes.
// The resolver separately coalesces these UI refreshes into one lookup per address.
func (u *trayUI) refreshMetadata(live []engine.SlotStats) {
	var key strings.Builder
	for _, s := range live {
		fmt.Fprintf(&key, "%s/%s/%s\x00", s.Name, s.IP, s.IP6)
	}
	if key.String() != u.adaptersKey {
		u.adaptersKey = key.String()
		u.kinds = nics.AdapterKinds()
		u.adapters = nil
		for _, s := range live {
			ifc, err := net.InterfaceByName(s.Name)
			if err == nil {
				u.adapters = append(u.adapters, nics.Nic{Name: s.Name, Index: ifc.Index, IP: net.ParseIP(s.IP), IP6: net.ParseIP(s.IP6)})
			}
		}
	}
	u.providers.Refresh(u.adapters, u.prefs.LookupISP)
}

func (u *trayUI) toggleISP() {
	p, err := state.LoadTrayPreferences(u.stateDir)
	if err == nil {
		p.LookupISP = !u.ispItem.Checked() // what the click asked for, whatever the file says by now
		err = state.SaveTrayPreferences(u.stateDir, p)
	}
	if err != nil {
		u.lastErr = "ISP lookup preference: " + err.Error()
		logx.Printf("error: %s\n", u.lastErr)
		return
	}
	u.applyPrefs(p)
}

// applyPrefs puts preferences read from disk on screen: net-merge isp-names or alias may have
// changed them since the tray started.
func (u *trayUI) applyPrefs(p state.TrayPreferences) {
	u.prefs = p
	if p.LookupISP {
		u.ispItem.Check()
	} else {
		u.ispItem.Uncheck()
	}
	u.providers.Refresh(u.adapters, p.LookupISP) // turning off cancels pending requests now
}

func adapterRow(s engine.SlotStats, on bool, alias, isp string) string {
	name := s.Name
	if alias != "" {
		name = alias
	}
	if isp != "" && isp != name {
		name += " · " + shorten(isp, 45)
	}
	// Keep the numeric traffic suffix left-to-right after an Arabic/Hebrew alias.
	txt := fmt.Sprintf("%s\u200e  ↓%s ↑%s", name, mbps(s.LinkIn), mbps(s.LinkOut))
	if s.LimitMbps > 0 {
		txt += "  max " + strconv.FormatFloat(s.LimitMbps, 'f', -1, 64)
	}
	if on && s.CoolMbps > 0 { // only traffic net-merge relays is held back, so say it only while merging
		txt += "  cooling " + strconv.FormatFloat(s.CoolMbps, 'f', -1, 64)
	}
	if s.State != "up" && s.State6 != "up" { // neither family verified yet, or no internet
		txt += "  - " + s.State
	}
	return txt
}

// Windows 11 shows only the first 64 characters of a tray tooltip (measured: the text stopped mid-
// line at exactly 64), although the API accepts 128. So the hover text drops detail until it fits.
const tooltipMax = 63

// stateWord is how the tray names the two states.
func stateWord(on bool) string {
	if on {
		return "Merging"
	}
	return "Paused"
}

// versionLabel is the line above Quit, so a bug report has the version without a terminal.
// Release builds pass "0.3.3" and get "v0.3.3"; a build from source says "dev".
func versionLabel(v string) string {
	if v = strings.TrimSpace(v); v == "" {
		v = "dev"
	}
	return withV(v)
}

// updateLabel is the version line once GitHub has a newer release.
func updateLabel(running string) string { return versionLabel(running) + " (Update Available)" }

// withV adds the "v" that releases are tagged with, unless the build says "dev" or has one already.
func withV(v string) string {
	if v == "" || v == "dev" || strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

// trayTooltip lists each adapter's speed and a Total line, e.g.
//
//	Merging
//	Eth 3 ↓16 ↑0.2
//	Eth 4 ↓79 ↑7.0
//	Total ↓95 ↑7.2 Mbps
//
// It drops detail (the app name, then per-adapter upload, then the unit) until it fits; every
// adapter keeps its download speed and the total is always shown.
func trayTooltip(state string, down, up float64, live []engine.SlotStats) string {
	build := func(head string, withUp bool, unit string) string {
		lines := []string{head}
		for _, s := range live {
			l := shortName(s.Name) + " ↓" + mbps(s.LinkIn)
			if withUp {
				l += " ↑" + mbps(s.LinkOut)
			}
			if s.State == "no internet" && s.State6 != "up" {
				l += " (no net)"
			}
			lines = append(lines, l)
		}
		lines = append(lines, "Total ↓"+mbps(down)+" ↑"+mbps(up)+unit)
		return strings.Join(lines, "\n")
	}
	leanest := build(state, false, "")
	for _, t := range []string{
		build("net-merge · "+state, true, " Mbps"),
		build(state, true, " Mbps"),
		build(state, false, " Mbps"),
		leanest,
	} {
		if utf16Len(t) <= tooltipMax {
			return t
		}
	}
	return shorten(leanest, tooltipMax)
}

// shortName keeps adapter names short enough for the tooltip ("Ethernet 3" -> "Eth 3").
var shortNamer = strings.NewReplacer("Ethernet", "Eth", "Wi-Fi", "WiFi", "Local Area Connection", "LAN", "Cellular", "Cell")

func shortName(n string) string { return shortNamer.Replace(n) }

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// mbps formats bytes/s as Mbit/s compactly: one decimal below 10, whole numbers above.
func mbps(bytesPerSec float64) string { return Mbps(bytesPerSec) }

// Mbps writes a rate the way the tray does, for other places that show one.
func Mbps(bytesPerSec float64) string {
	m := bytesPerSec * 8 / 1e6
	if m < 9.95 {
		return fmt.Sprintf("%.1f", m)
	}
	return fmt.Sprintf("%.0f", m)
}

// shorten cuts s to at most n UTF-16 units (what Windows counts), ending in an ellipsis.
func shorten(s string, n int) string {
	if utf16Len(s) <= n {
		return s
	}
	units := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if units+w > n-1 {
			return s[:i] + "…"
		}
		units += w
	}
	return s
}

// saveSetting changes one saved tray choice and leaves the others as they are.
func (u *trayUI) saveSetting(set func(*state.Settings)) error {
	s, _ := state.LoadSettings(u.stateDir) // a broken file is replaced
	set(&s)
	return state.SaveSettings(u.stateDir, s)
}

// coolTip explains the opt-in. A phone is always checked for internet gently and kept off light
// traffic when another link is as fast; this box only adds the slowdown, which costs speed.
func coolTip(mbitPerSec float64) string {
	return "Off: a phone hotspot keeps its full speed. Ticked: after 3 minutes of heavy use a phone hotspot is held at " +
		limitText(mbitPerSec) + " until it has had a rest, so it stays cooler. Remembered after a restart."
}

// limitPresets are the caps offered in each adapter's submenu, in Mbit/s.
var limitPresets = []float64{1, 2, 5, 10, 20, 50, 100}

type limitClick struct {
	row        int
	name       string // set by `net-merge limit`, which knows the adapter by name, not row
	mbitPerSec float64
}

func limitLabel(mbitPerSec float64) string {
	if mbitPerSec == math.Trunc(mbitPerSec) {
		return fmt.Sprintf("%.0f", mbitPerSec)
	}
	return fmt.Sprintf("%.1f", mbitPerSec)
}

// limitText is a cap as the menu and status line show it, e.g. "12.5 Mbit/s".
func limitText(mbitPerSec float64) string {
	return limitLabel(mbitPerSec) + " Mbit/s"
}

func limitTip(mbitPerSec float64) string {
	if mbitPerSec <= 0 {
		return "No cap: the adapter may use its full speed."
	}
	return "Cap this adapter at " + limitText(mbitPerSec) +
		" for downloads and uploads, across all of its flows. Takes effect immediately."
}

// showLimit ticks the cap the adapter shown in row is using.
func (u *trayUI) showLimit(row int, mbitPerSec float64) {
	tick := func(it *menuItem, want bool) {
		if it != nil && it.Checked() != want {
			if want {
				it.Check()
			} else {
				it.Uncheck()
			}
		}
	}
	tick(u.limitUnlim[row], mbitPerSec <= 0)
	for i, it := range u.limitPreset[row] {
		tick(it, math.Abs(limitPresets[i]-mbitPerSec) < 0.01)
	}
}

// applyLimit caps the adapter with this name; 0 removes the cap. It runs on the menu goroutine,
// so the checkmarks can be updated right away instead of on the next refresh.
func (u *trayUI) applyLimit(name string, mbitPerSec float64) {
	if name == "" {
		return
	}
	u.sched.SetLimit(name, mbitPerSec)
	if err := state.SaveLimits(u.stateDir, u.sched.Limits()); err != nil {
		u.lastErr = "speed limit: " + err.Error()
		logx.Printf("error: %v\n", err)
	}
	for i, n := range u.rowNames {
		if n == name {
			u.showLimit(i, mbitPerSec)
		}
	}
}

// refreshSpeed keeps the speed beside the icon current, if Show Speed is ticked.
func (u *trayUI) refreshSpeed(on bool, live []engine.SlotStats) {
	down, up := "", ""
	if u.speedItem != nil && u.showSpeed {
		if d, p, ok := speedNow(on, live, defaultAddr); ok {
			down, up = mbps(d), mbps(p)
		}
	}
	if key := fmt.Sprint(on, down, " ", up); key != u.lastSpeed {
		setTraySpeed(down, up, on)
		u.lastSpeed = key
	}
}

// speedNow is the traffic to show: every adapter together while merging, else the default adapter's.
func speedNow(on bool, live []engine.SlotStats, defaultAddr func() string) (down, up float64, ok bool) {
	if on {
		for _, s := range live {
			down, up = down+s.LinkIn, up+s.LinkOut
		}
		return down, up, true
	}
	if addr := defaultAddr(); addr != "" {
		for _, s := range live {
			if s.IP == addr || s.IP6 == addr {
				return s.LinkIn, s.LinkOut, true
			}
		}
	}
	return 0, 0, false
}

// defaultAddr is the local address the system would use for the internet, so the default adapter's.
// Connecting a UDP socket only picks the route: nothing is sent.
func defaultAddr() string {
	for _, target := range []string{"1.1.1.1:53", "[2606:4700:4700::1111]:53"} {
		if c, err := net.Dial("udp", target); err == nil {
			addr := c.LocalAddr().(*net.UDPAddr).IP.String()
			c.Close()
			return addr
		}
	}
	return ""
}

// speedClicks is nil, which never fires in a select, where there is no Show Speed box.
func (u *trayUI) speedClicks() <-chan struct{} {
	if u.speedItem == nil {
		return nil
	}
	return u.speedItem.ClickedCh
}

func (u *trayUI) doAction(fn func() error) error {
	if u.actions == nil {
		return fn()
	}
	done := make(chan error, 1)
	u.actions <- func() { done <- fn() }
	return <-done
}

func (u *trayUI) setGameMode(on bool) error {
	u.mu.Lock()
	u.lastErr = ""
	u.mu.Unlock()
	if err := u.saveSetting(func(s *state.Settings) { s.GameMode = on }); err != nil {
		u.mu.Lock()
		u.lastErr = "игровой режим: " + err.Error()
		u.mu.Unlock()
		return err
	}
	if u.gameItem != nil {
		if on {
			u.gameItem.Check()
		} else {
			u.gameItem.Uncheck()
		}
	}
	u.sched.SetGameMode(on)
	return nil
}

func (u *trayUI) setAutoPause(on bool) error {
	if err := u.saveSetting(func(s *state.Settings) { s.AutoPauseDisabled = !on }); err != nil {
		return err
	}
	if u.autoItem != nil {
		if on {
			u.autoItem.Check()
		} else {
			u.autoItem.Uncheck()
		}
	}
	u.ap.setEnabled(on, u.tun.IsOn())
	return nil
}

func (u *trayUI) setAutostart(on bool) error {
	u.mu.Lock()
	u.lastErr = ""
	u.mu.Unlock()
	if err := platform.SetAutostart(on); err != nil {
		u.mu.Lock()
		u.lastErr = "автозапуск: " + err.Error()
		u.mu.Unlock()
		return err
	}
	if u.signInItem != nil {
		if on {
			u.signInItem.Check()
		} else {
			u.signInItem.Uncheck()
		}
	}
	return nil
}

func (u *trayUI) setPhoneCooling(on bool) error {
	u.mu.Lock()
	u.lastErr = ""
	u.mu.Unlock()
	if err := u.saveSetting(func(s *state.Settings) { s.PhoneCooling = on }); err != nil {
		u.mu.Lock()
		u.lastErr = "беречь модем: " + err.Error()
		u.mu.Unlock()
		return err
	}
	if u.coolItem != nil {
		if on {
			u.coolItem.Check()
		} else {
			u.coolItem.Uncheck()
		}
	}
	u.sched.SetPhoneCooling(on)
	return nil
}

func (u *trayUI) setShowSpeed(on bool) error {
	if err := u.saveSetting(func(s *state.Settings) { s.HideSpeed = !on }); err != nil {
		return err
	}
	if u.speedItem != nil {
		if on {
			u.speedItem.Check()
		} else {
			u.speedItem.Uncheck()
		}
	}
	u.showSpeed = on
	return nil
}

func (u *trayUI) setV6Mode(modeStr string) error {
	m, ok := engine.ParseV6Mode(modeStr)
	if !ok {
		return fmt.Errorf("неверный режим IPv6: %s", modeStr)
	}
	if err := u.saveSetting(func(s *state.Settings) { s.V6Mode = modeStr }); err != nil {
		return err
	}
	u.bal.SetV6Mode(m)
	if u.v6Item != nil {
		if m == engine.V6Auto {
			u.v6Item.Check()
		} else {
			u.v6Item.Uncheck()
		}
	}
	return nil
}

// SnapshotState implements ui.Controller for the web dashboard.
func (u *trayUI) SnapshotState() ui.DashboardState {
	on := u.tun.IsOn()
	settings, _ := state.LoadSettings(u.stateDir)
	prefs, _ := state.LoadTrayPreferences(u.stateDir)

	snap := u.sched.Snapshot()
	slotMap := make(map[string]engine.SlotStats, len(snap))
	var totalDown, totalUp, totalWeight float64
	for _, s := range snap {
		if s.Present {
			slotMap[s.Name] = s
			totalDown += s.LinkIn
			totalUp += s.LinkOut
			totalWeight += s.Weight
		}
	}

	u.mu.RLock()
	kinds := u.kinds
	vst := u.vpnStatus
	lastErr := u.lastErr
	u.mu.RUnlock()

	disMap := make(map[string]bool, len(settings.DisabledAdapters))
	for _, d := range settings.DisabledAdapters {
		disMap[strings.ToLower(strings.TrimSpace(d))] = true
	}

	var allNics []nics.Nic
	if u.discoverAll != nil {
		allNics, _ = u.discoverAll()
	}

	seen := map[string]bool{}
	var adapters []ui.AdapterView
	addView := func(name string, s engine.SlotStats, enabled bool, nicPhone bool, ip4, ip6 string) {
		seen[name] = true
		kind := string(kinds[name])
		if kind == "" {
			kind = string(nics.Unknown)
		}
		wpct := 0
		if enabled && totalWeight > 0 {
			wpct = int(math.Round(s.Weight / totalWeight * 100))
		}
		if s.IP != "" {
			ip4 = s.IP
		}
		if s.IP6 != "" {
			ip6 = s.IP6
		}
		st := s.State
		if !enabled && st == "" {
			st = "-"
		}
		adapters = append(adapters, ui.AdapterView{
			Name:       name,
			Alias:      prefs.Aliases[name],
			Kind:       kind,
			ISP:        u.providers.Get(name),
			IP:         ip4,
			IP6:        ip6,
			State:      st,
			State6:     s.State6,
			Enabled:    enabled,
			DownMbps:   s.LinkIn * 8 / 1e6,
			UpMbps:     s.LinkOut * 8 / 1e6,
			RelayMbps:  (s.RateIn + s.RateOut) * 8 / 1e6,
			Active:     s.Active,
			Total:      s.Total,
			Failed:     s.Failed,
			Weight:     s.Weight,
			WeightPct:  wpct,
			LimitMbps:  s.LimitMbps,
			Phone:      s.Phone || nicPhone,
			CoolMbps:   s.CoolMbps,
			PingMs:     s.PingMs,
			TotalBytes: s.TotalLinkBytes,
			DataCapGB:  settings.DataCapsGB[name],
			CapReached: s.CapReached,
		})
	}

	for _, s := range snap {
		if s.Present {
			addView(s.Name, s, !disMap[strings.ToLower(s.Name)], s.Phone, s.IP, s.IP6)
		}
	}
	for _, n := range allNics {
		if seen[n.Name] {
			continue
		}
		var ip4, ip6 string
		if n.IP != nil {
			ip4 = n.IP.String()
		}
		if n.IP6 != nil {
			ip6 = n.IP6.String()
		}
		addView(n.Name, engine.SlotStats{}, !disMap[strings.ToLower(n.Name)], n.Phone, ip4, ip6)
	}

	var vt vpn.TrafficStats
	if u.router != nil {
		vt = u.router.Stats()
		if !vst.Detected {
			vst = u.router.Status()
		}
	}
	var logs []string
	if u.logBuf != nil {
		logs = u.logBuf.Lines()
	}

	v6Str := "auto"
	switch u.bal.V6Mode() {
	case engine.V6On:
		v6Str = "on"
	case engine.V6Off:
		v6Str = "off"
	}

	var speedSt ui.SpeedTestStatus
	if u.speedTest != nil {
		speedSt = u.speedTest.Status()
	}

	return ui.DashboardState{
		Version:       versionLabel(u.version),
		Merging:       on,
		AutoPaused:    !on && u.ap.enabled && u.ap.waiting && !u.ap.manualOff,
		LastError:     lastErr,
		TotalDownMbps: totalDown * 8 / 1e6,
		TotalUpMbps:   totalUp * 8 / 1e6,
		Adapters:      adapters,
		VPN:           vst,
		VPNTraffic:    vt,
		VPNMode:       settings.EffectiveVPNMode(),
		VPNSocksAddr:  settings.VPNSocksAddr,
		KillSwitch:    settings.KillSwitch,
		BypassList:    settings.EffectiveBypass(),
		Strategy:      u.sched.Strategy(),
		SpeedTest:     speedSt,
		GameMode:      u.sched.GameMode(),
		AutoPause:     u.ap.enabled,
		PhoneCooling:  u.sched.PhoneCooling(),
		Autostart:     platform.AutostartEnabled(),
		ShowSpeed:     u.showSpeed,
		LookupISP:     prefs.LookupISP,
		V6Mode:        v6Str,
		Logs:          logs,
	}
}

func (u *trayUI) SetMerging(on bool) error {
	return u.doAction(func() error {
		u.manual(on)
		u.refresh()
		return nil
	})
}

func (u *trayUI) SetVPNConfig(req ui.VPNConfigAction) error {
	mode := vpn.ParseMode(req.Mode)
	if err := u.saveSetting(func(s *state.Settings) {
		s.VPNMode = string(mode)
		s.VPNSocksAddr = req.SocksAddr
		s.KillSwitch = req.KillSwitch
	}); err != nil {
		return err
	}
	if u.router != nil {
		cfg := u.router.Config()
		cfg.Mode = mode
		cfg.SocksAddr = req.SocksAddr
		cfg.KillSwitch = req.KillSwitch
		u.router.SetConfig(cfg)
		st := vpn.Detect(cfg.SocksAddr, u.tun.Index())
		u.router.SetStatus(st)
		u.mu.Lock()
		u.vpnStatus = st
		u.mu.Unlock()
	}
	return nil
}

func (u *trayUI) SetAdapterConfig(req ui.AdapterAction) error {
	if strings.TrimSpace(req.Name) == "" {
		return fmt.Errorf("не указано имя адаптера")
	}
	switch req.Action {
	case "enable", "disable":
		err := u.saveSetting(func(s *state.Settings) {
			var next []string
			for _, d := range s.DisabledAdapters {
				if !strings.EqualFold(d, req.Name) {
					next = append(next, d)
				}
			}
			if req.Action == "disable" {
				next = append(next, req.Name)
			}
			s.DisabledAdapters = next
		})
		if err != nil {
			return err
		}
		if u.rescan != nil {
			u.rescan()
		}
		return nil

	case "limit":
		return u.doAction(func() error {
			u.applyLimit(req.Name, req.LimitMbps)
			return nil
		})

	case "alias":
		if err := state.SetAlias(u.stateDir, req.Name, req.Alias); err != nil {
			return err
		}
		return u.doAction(func() error {
			if p, err := state.LoadTrayPreferences(u.stateDir); err == nil {
				u.applyPrefs(p)
			}
			return nil
		})

	case "phone":
		err := u.saveSetting(func(s *state.Settings) {
			if s.PhoneOverrides == nil {
				s.PhoneOverrides = map[string]bool{}
			}
			s.PhoneOverrides[req.Name] = req.Phone
		})
		if err != nil {
			return err
		}
		if u.rescan != nil {
			u.rescan()
		}
		return nil

	case "datacap":
		gb := req.DataCapGB
		if gb < 0 {
			gb = 0
		}
		err := u.saveSetting(func(s *state.Settings) {
			if s.DataCapsGB == nil {
				s.DataCapsGB = map[string]float64{}
			}
			if gb == 0 {
				delete(s.DataCapsGB, req.Name)
			} else {
				s.DataCapsGB[req.Name] = gb
			}
		})
		if err != nil {
			return err
		}
		u.sched.SetDataCap(req.Name, gb)
		return nil
	}
	return fmt.Errorf("неизвестное действие для адаптера: %s", req.Action)
}

func (u *trayUI) SetBypass(req ui.BypassAction) error {
	var updated []string
	err := u.saveSetting(func(s *state.Settings) {
		cur := s.EffectiveBypass()
		seen := make(map[string]bool, len(cur))
		var list []string
		for _, item := range cur {
			low := strings.ToLower(strings.TrimSpace(item))
			if low != "" && !seen[low] {
				seen[low] = true
				list = append(list, low)
			}
		}
		switch req.Action {
		case "add":
			exe := strings.ToLower(strings.TrimSpace(req.Exe))
			if exe != "" && !seen[exe] {
				list = append(list, exe)
			}
		case "remove":
			target := strings.ToLower(strings.TrimSpace(req.Exe))
			filtered := list[:0]
			for _, item := range list {
				if item != target {
					filtered = append(filtered, item)
				}
			}
			list = filtered
		case "preset":
			for _, p := range ui.PresetExes(req.Preset) {
				if !seen[p] {
					seen[p] = true
					list = append(list, p)
				}
			}
		}
		s.BypassProcesses = list
		s.BypassConfigured = true
		updated = list
	})
	if err != nil {
		return err
	}
	if u.router != nil {
		cfg := u.router.Config()
		cfg.BypassProcesses = updated
		u.router.SetConfig(cfg)
	}
	return nil
}

func (u *trayUI) SetSettings(req ui.SettingsAction) error {
	return u.doAction(func() error {
		switch req.Key {
		case "game_mode":
			return u.setGameMode(req.BoolVal)
		case "auto_pause":
			return u.setAutoPause(req.BoolVal)
		case "phone_cooling":
			return u.setPhoneCooling(req.BoolVal)
		case "autostart":
			return u.setAutostart(req.BoolVal)
		case "show_speed":
			return u.setShowSpeed(req.BoolVal)
		case "lookup_isp":
			p, err := state.LoadTrayPreferences(u.stateDir)
			if err != nil {
				return err
			}
			p.LookupISP = req.BoolVal
			if err := state.SaveTrayPreferences(u.stateDir, p); err != nil {
				return err
			}
			u.applyPrefs(p)
			return nil
		case "v6_mode":
			return u.setV6Mode(req.StrVal)
		case "strategy":
			norm := engine.NormalizeStrategy(req.StrVal)
			if err := u.saveSetting(func(s *state.Settings) { s.Strategy = norm }); err != nil {
				return err
			}
			u.sched.SetStrategy(norm)
			return nil
		}
		return fmt.Errorf("неизвестная настройка: %s", req.Key)
	})
}

func (u *trayUI) RunSpeedTest(action, mode string) error {
	if u.speedTest == nil {
		return fmt.Errorf("модуль теста скорости не инициализирован")
	}
	if action == "stop" {
		u.speedTest.Stop()
		return nil
	}
	return u.speedTest.Start(mode)
}

func (u *trayUI) CleanupRoutes() error {
	return u.doAction(func() error {
		tun.CleanupStale()
		return nil
	})
}

func (u *trayUI) QuitApp() {
	systray.Quit()
}
