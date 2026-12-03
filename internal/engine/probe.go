package engine

import (
	"net"
	"time"

	"net-merge/internal/nics"
)

// Internet reachability probes: a TCP connect to well-known anycast IPs, bound to the NIC.
// Includes Yandex DNS (77.88.8.8 / 77.88.8.1) alongside Google and Cloudflare so ISPs that
// filter 1.1.1.1 do not falsely mark healthy Russian links as having no internet.
var probeTargets = [2][]string{
	Fam4: {"77.88.8.8:443", "8.8.8.8:443", "77.88.8.1:443", "1.1.1.1:443"},
	Fam6: {"[2a02:6b8::feed:0ff]:443", "[2001:4860:4860::8888]:443", "[2606:4700:4700::1111]:443"},
}

const (
	probeTimeout   = 2 * time.Second
	probeEveryUp   = 15 * time.Second
	probeEveryDown = 4 * time.Second
)

func probe(sl *Slot, f Family) bool {
	ok, _ := probeWithRTT(sl, f)
	return ok
}

func probeWithRTT(sl *Slot, f Family) (bool, time.Duration) {
	ip := sl.ip(f)
	if ip == nil {
		return false, 0
	}
	network := "tcp4"
	if f == Fam6 {
		network = "tcp6"
	}
	targets := probeTargets[f]
	if len(targets) == 0 {
		return false, 0
	}
	type probeRes struct {
		ok  bool
		rtt time.Duration
	}
	res := make(chan probeRes, len(targets))
	for _, t := range targets {
		go func(target string) {
			start := time.Now()
			d := net.Dialer{LocalAddr: &net.TCPAddr{IP: ip}, Control: nics.ForceEgress(sl.Index, f == Fam6), Timeout: probeTimeout}
			if c, err := d.Dial(network, target); err == nil {
				rtt := time.Since(start)
				c.Close()
				res <- probeRes{ok: true, rtt: rtt}
				return
			}
			res <- probeRes{}
		}(t)
	}
	for range targets {
		if r := <-res; r.ok {
			return true, r.rtt
		}
	}
	return false, 0
}

type probeJob struct {
	sl *Slot
	f  Family
}

// RunProbes checks every adapter's internet access per address family: new ones immediately,
// healthy ones occasionally, dead ones more often so they rejoin quickly. A tether with no data
// or a captive-portal Wi-Fi therefore never receives flows, and a recovered link is used again
// within seconds. Runs until stop is closed (nil = forever).
func (s *Scheduler) RunProbes(stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		for _, j := range s.probeDue() {
			go func() {
				defer j.sl.probing[j.f].Store(false)
				ok, rtt := probeWithRTT(j.sl, j.f)
				s.SetStateRTT(j.sl, j.f, ok, rtt)
			}()
		}
	}
}

// probeDue returns the (slot, family) pairs that need a probe now and marks them in flight.
func (s *Scheduler) probeDue() []probeJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var due []probeJob
	for _, sl := range s.slots {
		if !sl.present {
			continue
		}
		for _, f := range []Family{Fam4, Fam6} {
			if sl.ip(f) == nil || sl.probing[f].Load() {
				continue
			}
			every := probeEveryUp
			switch sl.state[f] {
			case stateUnknown:
				every = 0
			case stateDown:
				every = probeEveryDown
			case stateUp:
				// A probe wakes a phone's mobile radio, which then stays on for seconds. So a
				// phone that is up is probed rarely, and not at all while traffic arrives over
				// it: that proves as much as a probe does. A timed-out connection brings the
				// probe forward (see Suspect).
				if sl.phone.Load() && !sl.suspect[f] {
					every = probeEveryPhone
				}
			}
			if now.Sub(sl.lastProbe[f]) < every {
				continue
			}
			sl.lastProbe[f], sl.suspect[f] = now, false
			if every == probeEveryPhone && now.Sub(sl.heard[f]) < probeEveryUp { // arriving now, not just some time ago
				continue
			}
			sl.probing[f].Store(true)
			due = append(due, probeJob{sl, f})
		}
	}
	return due
}
