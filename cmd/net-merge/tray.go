package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"net-merge/internal/logx"
	"net-merge/internal/nics"
	"net-merge/internal/platform"
	"net-merge/internal/state"
	"net-merge/internal/tray"
	"net-merge/internal/tun"
	"net-merge/internal/ui"
	"net-merge/internal/vpn"
)

func cmdTray(args []string) {
	fs := flag.NewFlagSet("tray", flag.ExitOnError)
	var c common
	c.register(fs)
	hidden := fs.Bool("hidden", true, "hide the console window of the elevated process")
	minimized := fs.Bool("minimized", false, "start minimized to tray without opening dashboard")
	startOff := fs.Bool("off", false, "start with system-wide mode OFF (default: ON)")
	autoPause := fs.Bool("auto-pause", true, "pause by itself when fewer than two connections work, and resume when two do (pausing by hand always wins)")
	fs.Parse(args)

	if !platform.IsAdmin() {
		child := append([]string{"tray"}, args...)
		if c.stateDir != state.DefaultDir() { // the macOS passwordless rule only matches a bare `tray`
			child = append(child, "-state-dir", c.stateDir)
		}
		if err := platform.RelaunchTray(child, *hidden); err != nil {
			die(err)
		}
		fmt.Println("Approve the admin prompt. Look for the NetMerge VPN icon in the system tray.")
		return
	}
	if !platform.SingleInstance() {
		if !*minimized {
			_ = state.SendMarker(c.stateDir, "show")
		}
		fmt.Println("NetMerge VPN is already running.")
		return
	}
	logBuf := ui.NewLogBuffer(250)
	c.logExtra = logBuf
	if c.logFile == "" {
		c.stats = 0 // nobody is watching a hidden console
		if !platform.HasConsole() {
			c.logFile = filepath.Join(c.stateDir, "net-merge.log") // windowless build: keep a log for diagnosis
		}
	}
	if err := c.setup(); err != nil {
		die(err)
	}
	if err := tun.EnsureDriver(); err != nil {
		die(err)
	}
	if err := platform.CheckDriver(); err != nil {
		die(err)
	}

	t := tun.New(nil)
	t.MTU = c.mtu
	mode := func() string {
		if t.IsOn() {
			return "system-wide (tray)"
		}
		return ""
	}
	sched, bal, err := c.boot(mode)
	if err != nil {
		die(err)
	}
	t.B = bal

	settings, _ := state.LoadSettings(c.stateDir)
	router := vpn.NewRouter(bal, vpn.Config{
		Mode:            vpn.ParseMode(settings.EffectiveVPNMode()),
		SocksAddr:       settings.VPNSocksAddr,
		KillSwitch:      settings.KillSwitch,
		BypassProcesses: settings.EffectiveBypass(),
	})
	var lastErrDetect time.Time
	router.OnProxyError = func() vpn.Status {
		now := time.Now()
		if now.Sub(lastErrDetect) < 500*time.Millisecond {
			return router.Status()
		}
		lastErrDetect = now
		cfg := router.Config()
		st := vpn.Detect(cfg.SocksAddr, t.Index())
		router.SetStatus(st)
		return st
	}
	t.Proxy = router

	autoPauseOn := *autoPause
	if settings.AutoPauseDisabled {
		autoPauseOn = false
	}

	// Started at sign-in this process can beat the desktop shell by a fraction of a second. With no
	// taskbar the tray library fails to create the icon and never becomes ready, so wait for it.
	if !platform.WaitForTray(3 * time.Minute) {
		logx.Printf("warning: taskbar not found after 3 minutes, trying anyway\n")
	}
	ready := make(chan struct{})
	go func() { // safety net: if the icon still can't be created, exit so autostart can retry
		select {
		case <-ready:
		case <-time.After(30 * time.Second):
			logx.Printf("error: tray icon did not initialise within 30s; exiting so autostart can restart it\n")
			os.Exit(4)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { // logout, `launchctl bootout`, kill: turn off cleanly instead of leaving routes behind
		<-sig
		t.Close()
		state.Clear(c.stateDir)
		os.Exit(0)
	}()
	tray.RunWithUI(tray.Config{
		Tun:       t,
		Sched:     sched,
		Bal:       bal,
		Router:    router,
		LogBuf:    logBuf,
		StateDir:  c.stateDir,
		Version:   version,
		StartOn:   !*startOff,
		AutoPause: autoPauseOn,
		Minimized: *minimized,
		Ready:     ready,
		DiscoverAll: func() ([]nics.Nic, error) {
			ns, _, err := c.nicsDetailed()
			return ns, err
		},
		Rescan: func() {
			if ns, err := c.nicsEnabled(); err == nil {
				sched.Update(ns)
			}
		},
	})
}
