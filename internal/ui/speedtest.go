package ui

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"net-merge/internal/engine"
	"net-merge/internal/vpn"
)

// SpeedTestStatus describes a running or recently completed multi-stream speed test.
type SpeedTestStatus struct {
	Running     bool               `json:"running"`
	Completed   bool               `json:"completed"`
	Mode        string             `json:"mode"` // "vpn" or "direct"
	ProgressPct int                `json:"progress_pct"`
	CurrentMbps float64            `json:"current_mbps"`
	PeakMbps    float64            `json:"peak_mbps"`
	AvgMbps     float64            `json:"avg_mbps"`
	TotalMB     float64            `json:"total_mb"`
	AdapterMbps map[string]float64 `json:"adapter_mbps,omitempty"`
	Error       string             `json:"error,omitempty"`
}

// SpeedTester runs a 10-second multi-connection download benchmark through either the local VPN
// SOCKS5 proxy or directly across all physical adapters so the user can see combined bandwidth.
type SpeedTester struct {
	bal           *engine.Balancer
	sched         *engine.Scheduler
	socksProvider func() string

	mu     sync.Mutex
	cancel context.CancelFunc
	status SpeedTestStatus
}

func NewSpeedTester(bal *engine.Balancer, sched *engine.Scheduler, socksProvider func() string) *SpeedTester {
	return &SpeedTester{
		bal:           bal,
		sched:         sched,
		socksProvider: socksProvider,
	}
}

func (st *SpeedTester) Status() SpeedTestStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := st.status
	if st.status.AdapterMbps != nil {
		out.AdapterMbps = make(map[string]float64, len(st.status.AdapterMbps))
		for k, v := range st.status.AdapterMbps {
			out.AdapterMbps[k] = v
		}
	}
	return out
}

func (st *SpeedTester) Stop() {
	st.mu.Lock()
	cancel := st.cancel
	st.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

var speedTestURLs = []string{
	"https://speed.cloudflare.com/__down?bytes=50000000",
	"https://proof.ovh.net/files/100Mb.dat",
	"http://speedtest.tele2.net/100MB.zip",
}

func (st *SpeedTester) Start(mode string) error {
	if mode != "direct" {
		mode = "vpn"
	}
	st.mu.Lock()
	if st.status.Running {
		st.mu.Unlock()
		return fmt.Errorf("тест скорости уже выполняется")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	st.cancel = cancel
	st.status = SpeedTestStatus{
		Running:     true,
		Mode:        mode,
		AdapterMbps: map[string]float64{},
	}
	st.mu.Unlock()

	go st.run(ctx, cancel, mode)
	return nil
}

func (st *SpeedTester) run(ctx context.Context, cancel context.CancelFunc, mode string) {
	defer cancel()

	var socksAddr string
	if mode == "vpn" && st.socksProvider != nil {
		socksAddr = st.socksProvider()
	}

	transport := &http.Transport{
		DisableKeepAlives: false,
		MaxIdleConns:      24,
		DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			host, portStr, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			port, err := strconv.Atoi(portStr)
			if err != nil {
				return nil, err
			}
			if mode == "vpn" && socksAddr != "" {
				return vpn.DialSOCKS5ForTest(dctx, socksAddr, host, port)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(dctx, host)
			if err != nil || len(ips) == 0 {
				return st.bal.DialPinned(dctx, host, port)
			}
			targetIP := ips[0].IP.String()
			for _, ip := range ips {
				if ip.IP.To4() != nil {
					targetIP = ip.IP.String()
					break
				}
			}
			return st.bal.DialPinned(dctx, targetIP, port)
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{Transport: transport}
	var totalBytes atomic.Int64
	var anySuccess atomic.Bool
	var lastErr atomic.Value

	const workers = 12
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			buf := make([]byte, 32<<10)
			urlIdx := idx % len(speedTestURLs)
			for ctx.Err() == nil {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, speedTestURLs[urlIdx], nil)
				if err != nil {
					return
				}
				req.Header.Set("User-Agent", "NetMerge-VPN/1.1")
				resp, err := client.Do(req)
				if err != nil {
					lastErr.Store(err.Error())
					urlIdx = (urlIdx + 1) % len(speedTestURLs)
					select {
					case <-ctx.Done():
						return
					case <-time.After(200 * time.Millisecond):
						continue
					}
				}
				if resp.StatusCode != http.StatusOK {
					resp.Body.Close()
					lastErr.Store(fmt.Sprintf("HTTP %d", resp.StatusCode))
					urlIdx = (urlIdx + 1) % len(speedTestURLs)
					continue
				}
				anySuccess.Store(true)
				for ctx.Err() == nil {
					n, rerr := resp.Body.Read(buf)
					if n > 0 {
						totalBytes.Add(int64(n))
					}
					if rerr != nil {
						break
					}
				}
				resp.Body.Close()
			}
		}(i)
	}

	start := time.Now()
	lastSampleAt := start
	var lastBytes int64
	adapterSum := map[string]float64{}
	adapterSamples := map[string]int{}

	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case now := <-tick.C:
			curBytes := totalBytes.Load()
			dt := now.Sub(lastSampleAt).Seconds()
			if dt <= 0 {
				continue
			}
			curMbps := float64(curBytes-lastBytes) * 8 / dt / 1e6
			elapsed := now.Sub(start).Seconds()
			avgMbps := float64(curBytes) * 8 / max(elapsed, 0.1) / 1e6
			pct := min(100, int(elapsed/10.0*100))

			lastBytes = curBytes
			lastSampleAt = now

			for _, s := range st.sched.Snapshot() {
				if s.Present {
					adapterSum[s.Name] += s.LinkIn * 8 / 1e6
					adapterSamples[s.Name]++
				}
			}

			st.mu.Lock()
			if curMbps > st.status.PeakMbps {
				st.status.PeakMbps = curMbps
			}
			st.status.CurrentMbps = curMbps
			st.status.AvgMbps = avgMbps
			st.status.TotalMB = float64(curBytes) / (1024 * 1024)
			st.status.ProgressPct = pct
			for k, sum := range adapterSum {
				if n := adapterSamples[k]; n > 0 {
					st.status.AdapterMbps[k] = sum / float64(n)
				}
			}
			st.mu.Unlock()
		}
	}

	wg.Wait()
	elapsed := time.Since(start).Seconds()
	curBytes := totalBytes.Load()
	avgMbps := float64(curBytes) * 8 / max(elapsed, 0.1) / 1e6

	st.mu.Lock()
	st.status.Running = false
	st.status.Completed = true
	st.status.ProgressPct = 100
	st.status.AvgMbps = avgMbps
	st.status.TotalMB = float64(curBytes) / (1024 * 1024)
	if !anySuccess.Load() && curBytes == 0 {
		if msg, ok := lastErr.Load().(string); ok && msg != "" {
			st.status.Error = "Сервер теста недоступен: " + msg
		} else {
			st.status.Error = "Не удалось подключиться к серверам теста скорости"
		}
	}
	st.cancel = nil
	st.mu.Unlock()
}
