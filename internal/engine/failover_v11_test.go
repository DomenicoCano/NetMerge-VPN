package engine

import (
	"io"
	"net"
	"testing"
	"time"

	"net-merge/internal/nics"
)

type spyCloser struct {
	closed chan struct{}
}

func newSpyCloser() *spyCloser { return &spyCloser{closed: make(chan struct{})} }
func (s *spyCloser) Close() error {
	select {
	case <-s.closed:
	default:
		close(s.closed)
	}
	return nil
}

func TestZeroFreezeAbortOnDownAndRemoval(t *testing.T) {
	s := NewScheduler([]nics.Nic{nic("Wi-Fi", "10.0.0.1", 1), nic("Phone", "10.0.0.2", 1)})
	wifi, phone := s.slots[0], s.slots[1]
	s.SetStateRTT(wifi, Fam4, true, 12*time.Millisecond)
	s.SetStateRTT(phone, Fam4, true, 48*time.Millisecond)

	if got := s.Snapshot()[0].PingMs; got < 10 || got > 15 {
		t.Fatalf("expected PingMs ~12, got %v", got)
	}

	c1 := newSpyCloser()
	phone.registerConn(c1)
	s.SetStateRTT(phone, Fam4, false, 0)
	select {
	case <-c1.closed:
	case <-time.After(time.Second):
		t.Fatal("active socket on dropped adapter was not closed immediately")
	}

	// Removal via Update also closes active sockets.
	c2 := newSpyCloser()
	phone.registerConn(c2)
	s.Update([]nics.Nic{nic("Wi-Fi", "10.0.0.1", 1)})
	select {
	case <-c2.closed:
	case <-time.After(time.Second):
		t.Fatal("active socket on unplugged adapter was not closed immediately")
	}
}

func TestMergeStrategiesMaxAndFailover(t *testing.T) {
	s, wifi, phone := wifiAndPhone(100, 50)
	s.SetStateRTT(wifi, Fam4, true, 10*time.Millisecond)
	s.SetStateRTT(phone, Fam4, true, 50*time.Millisecond)

	// StrategyMax uses both Wi-Fi and Phone from flow #1.
	s.SetStrategy(StrategyMax)
	picks := acquireN(s, 4)
	if countBy(picks, "Wi-Fi") != 2 || countBy(picks, "iPhone") != 2 {
		t.Fatalf("StrategyMax want 2/2, got Wi-Fi=%d iPhone=%d", countBy(picks, "Wi-Fi"), countBy(picks, "iPhone"))
	}
	for _, sl := range picks {
		s.Release(sl)
	}

	// StrategyFailover keeps all traffic off Phone even under parallel load while Wi-Fi is up.
	s.SetStrategy(StrategyFailover)
	picks = acquireN(s, 6)
	if countBy(picks, "iPhone") != 0 {
		t.Fatalf("StrategyFailover used phone while Wi-Fi is up: %d", countBy(picks, "iPhone"))
	}
	for _, sl := range picks {
		s.Release(sl)
	}

	// When Wi-Fi drops, Failover immediately sends flows to Phone.
	s.SetStateRTT(wifi, Fam4, false, 0)
	got := s.Acquire(nil)
	if got != phone {
		t.Fatalf("StrategyFailover did not fall back to phone, got %v", got)
	}
	s.Release(got)
}

func TestDataCapSidelinesAdapterAndClosesConns(t *testing.T) {
	s := NewScheduler([]nics.Nic{nic("Wi-Fi", "10.0.0.1", 1), nic("Phone", "10.0.0.2", 1)})
	wifi, phone := s.slots[0], s.slots[1]
	s.SetState(wifi, Fam4, true)
	s.SetState(phone, Fam4, true)

	// Tiny cap (~1 MB) so we can cross it cleanly in unit test.
	s.SetDataCap("Phone", 0.001)
	c := newSpyCloser()
	phone.registerConn(c)

	phone.bytesIn[Fam4].Add(2 * 1024 * 1024)
	s.Tick(time.Second)

	select {
	case <-c.closed:
	case <-time.After(time.Second):
		t.Fatal("socket on data-capped adapter was not closed")
	}

	for range 6 {
		sl := s.Acquire(nil)
		if sl == phone {
			t.Fatal("data-capped adapter was still scheduled")
		}
		s.Release(sl)
	}

	// Lifting the cap re-enables scheduling.
	s.SetDataCap("Phone", 0)
	if s.Snapshot()[1].CapReached {
		t.Fatal("clearing data cap should reset CapReached")
	}
	_ = io.Discard
	_ = net.IPv4(127, 0, 0, 1)
}

func TestBufferbloatWeightDampening(t *testing.T) {
	s := NewScheduler([]nics.Nic{nic("Wi-Fi", "10.0.0.1", 1), nic("LTE", "10.0.0.2", 1)})
	s.SetAuto(true)
	wifi, lte := s.slots[0], s.slots[1]
	s.SetStateRTT(wifi, Fam4, true, 15*time.Millisecond)
	s.SetStateRTT(lte, Fam4, true, 480*time.Millisecond)
	wifi.peak[Fam4] = 50 * bytesPerMbit
	lte.peak[Fam4] = 50 * bytesPerMbit

	s.Tick(time.Second)
	if lte.weight[Fam4] >= 0.6 {
		t.Fatalf("expected bufferbloat dampening to lower LTE weight below 0.6, got %v", lte.weight[Fam4])
	}
}
