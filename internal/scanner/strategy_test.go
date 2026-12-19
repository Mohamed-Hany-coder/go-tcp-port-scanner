package scanner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

// simNetwork is a simulated target. Used inside a synctest bubble it runs on a
// virtual clock, so comparisons are repeatable and finish almost instantly.
type simNetwork struct {
	rtt      time.Duration
	open     map[int]bool
	filtered func(port int) bool // ports that never answer
	capacity int64               // simultaneous packets before loss; 0 = unlimited

	inTransit atomic.Int64
	packets   atomic.Int64
}

func (n *simNetwork) DialContext(ctx context.Context, _, address string) (net.Conn, error) {
	_, portText, _ := net.SplitHostPort(address)
	port, _ := strconv.Atoi(portText)
	n.packets.Add(1)

	lost := n.filtered != nil && n.filtered(port)
	if !lost {
		lost = n.inTransit.Add(1) > n.capacity && n.capacity > 0
		if lost {
			n.inTransit.Add(-1)
		}
	}
	if lost {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer n.inTransit.Add(-1)

	select {
	case <-time.After(n.rtt):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if n.open[port] {
		return &stubConn{}, nil
	}
	return nil, errRefusedForTest
}

func portRange(first, last int) []int {
	list := make([]int, 0, last-first+1)
	for port := first; port <= last; port++ {
		list = append(list, port)
	}
	return list
}

func simConfig(algorithm config.Algorithm, ports []int, workers int) config.Config {
	return config.Config{
		Host: "127.0.0.1", PortsSpec: "simulated", Ports: ports,
		Timeout: time.Second, Workers: workers, Retries: 1,
		Algorithm: algorithm, Format: config.FormatText,
	}
}

// simulate scans a fresh simulated network and returns the report.
func simulate(t *testing.T, cfg config.Config, build func() *simNetwork) results.Report {
	t.Helper()
	var report results.Report
	synctest.Test(t, func(t *testing.T) {
		var err error
		report, err = New(build(), nil).Scan(t.Context(), cfg)
		if err != nil {
			t.Fatalf("Scan returned unexpected error: %v", err)
		}
	})
	return report
}

func TestEveryAlgorithmFindsTheSamePorts(t *testing.T) {
	scanned := portRange(1, 300)
	for _, algorithm := range config.Algorithms() {
		for _, order := range config.PortOrders() {
			t.Run(fmt.Sprintf("%s/%s", algorithm, order), func(t *testing.T) {
				cfg := simConfig(algorithm, scanned, 20)
				cfg.Order = order
				report := simulate(t, cfg, func() *simNetwork {
					return &simNetwork{
						rtt:      10 * time.Millisecond,
						open:     map[int]bool{22: true, 80: true, 300: true},
						filtered: func(port int) bool { return port%50 == 1 },
					}
				})
				want := results.Summary{Open: 3, Closed: 291, Timeout: 6, Total: 300}
				if report.Summary != want {
					t.Errorf("Summary = %+v, want %+v", report.Summary, want)
				}
				for i, r := range report.Results {
					if r.Port != scanned[i] {
						t.Fatalf("Results[%d].Port = %d, want %d", i, r.Port, scanned[i])
					}
				}
				wantPeak := 20
				if algorithm == config.AlgorithmSequential {
					wantPeak = 1
				}
				if report.PeakConcurrency != wantPeak {
					t.Errorf("PeakConcurrency = %d, want %d", report.PeakConcurrency, wantPeak)
				}
			})
		}
	}
}

// TestAlgorithmComparison prints the comparison table used in the README:
//
//	go test -v -run TestAlgorithmComparison ./internal/scanner
func TestAlgorithmComparison(t *testing.T) {
	open := map[int]bool{}
	for port := 20; port <= 1000; port += 20 {
		open[port] = true // 50 open ports
	}
	scenarios := []struct {
		name   string
		rounds int // averaged, because packet loss depends on goroutine scheduling
		build  func() *simNetwork
	}{
		{"responsive host", 1, func() *simNetwork {
			return &simNetwork{rtt: 20 * time.Millisecond, open: open}
		}},
		{"1 in 10 filtered", 1, func() *simNetwork {
			return &simNetwork{rtt: 20 * time.Millisecond, open: open,
				filtered: func(port int) bool { return port%10 == 5 }}
		}},
		{"firewalled host", 1, func() *simNetwork {
			return &simNetwork{rtt: 20 * time.Millisecond, open: open,
				filtered: func(port int) bool { return !open[port] }}
		}},
		{"overloaded host", 40, func() *simNetwork {
			return &simNetwork{rtt: 20 * time.Millisecond, open: open, capacity: 30}
		}},
	}

	type key struct {
		scenario  string
		algorithm config.Algorithm
	}
	type average struct {
		duration time.Duration
		open     float64
	}
	got := map[key]average{}
	for _, sc := range scenarios {
		for _, algorithm := range config.Algorithms() {
			var avg average
			for range sc.rounds {
				report := simulate(t, simConfig(algorithm, portRange(1, 1000), 100), sc.build)
				avg.duration += report.Duration / time.Duration(sc.rounds)
				avg.open += float64(report.Summary.Open) / float64(sc.rounds)
			}
			got[key{sc.name, algorithm}] = avg
			t.Logf("%-17s %-11s %9.2fs  open found %4.1f/50", sc.name, algorithm, avg.duration.Seconds(), avg.open)
		}
	}

	duration := func(scenario string, algorithm config.Algorithm) time.Duration {
		return got[key{scenario, algorithm}].duration
	}
	for _, sc := range scenarios {
		if duration(sc.name, config.AlgorithmPool) >= duration(sc.name, config.AlgorithmSequential) {
			t.Errorf("%s: pool is not faster than sequential", sc.name)
		}
	}
	if duration("1 in 10 filtered", config.AlgorithmPool) >= duration("1 in 10 filtered", config.AlgorithmBatch) {
		t.Error("pool should beat batch when some ports are slow")
	}
	if duration("firewalled host", config.AlgorithmAdaptive) >= duration("firewalled host", config.AlgorithmPool)/2 {
		t.Error("adaptive should be at least twice as fast as pool on a firewalled host")
	}
	overloadedPool := got[key{"overloaded host", config.AlgorithmPool}].open
	overloadedAdaptive := got[key{"overloaded host", config.AlgorithmAdaptive}].open
	if overloadedAdaptive <= overloadedPool {
		t.Errorf("adaptive found %.1f open ports on average on an overloaded host, pool %.1f; want more", overloadedAdaptive, overloadedPool)
	}
}

func TestEveryAlgorithmStopsWhenCanceled(t *testing.T) {
	for _, algorithm := range config.Algorithms() {
		t.Run(string(algorithm), func(t *testing.T) {
			// synctest also fails the test if any goroutine is left behind.
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 2500*time.Millisecond)
				defer cancel()
				network := &simNetwork{filtered: func(int) bool { return true }}
				start := time.Now()

				report, err := New(network, nil).Scan(ctx, simConfig(algorithm, portRange(1, 500), 10))
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("error = %v, want context.DeadlineExceeded", err)
				}
				if elapsed := time.Since(start); elapsed != 2500*time.Millisecond {
					t.Errorf("stopped after %s, want immediately at 2.5s", elapsed)
				}
				if len(report.Results) != 500 || report.Summary.Total == 0 || report.Summary.Canceled == 0 {
					t.Errorf("unexpected Summary: %+v", report.Summary)
				}
			})
		})
	}
}

func TestScanLiveReportsEachPortOnce(t *testing.T) {
	for _, algorithm := range config.Algorithms() {
		t.Run(string(algorithm), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				network := &simNetwork{rtt: time.Millisecond, open: map[int]bool{7: true}}
				var seen []int
				_, err := New(network, nil).ScanLive(t.Context(), simConfig(algorithm, portRange(1, 60), 8), func(p Progress) {
					seen = append(seen, p.Result.Port)
					if p.Done != len(seen) || p.Total != 60 {
						t.Errorf("progress %d/%d, want %d/60", p.Done, p.Total, len(seen))
					}
					if p.Limit < 1 || p.Limit > 8 || p.Active > 8 {
						t.Errorf("Limit = %d, Active = %d, want at most 8", p.Limit, p.Active)
					}
				})
				if err != nil {
					t.Fatalf("ScanLive returned unexpected error: %v", err)
				}
				slices.Sort(seen)
				if !slices.Equal(seen, portRange(1, 60)) {
					t.Errorf("observed ports = %v, want 1-60 once each", seen)
				}
			})
		})
	}
}

// lossyDialer loses the first packets sent to some ports, then answers.
func lossyDialer(lose map[string]int) Dialer {
	var mu sync.Mutex
	return stubDialer{fn: func(ctx context.Context, _, address string) (net.Conn, error) {
		time.Sleep(time.Millisecond)
		mu.Lock()
		lost := lose[address] > 0
		lose[address]--
		mu.Unlock()
		if lost {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &stubConn{}, nil
	}}
}

func TestAdaptiveRechecksTimeoutsAfterProvenLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Port 1 answers on its retry, which proves loss. Port 2 loses both.
		dialer := lossyDialer(map[string]int{"127.0.0.1:1": 1, "127.0.0.1:2": 2})
		var history []results.Status // everything reported live for port 2
		report, err := New(dialer, nil).ScanLive(t.Context(), simConfig(config.AlgorithmAdaptive, portRange(1, 20), 10), func(p Progress) {
			if p.Result.Port == 2 {
				history = append(history, p.Result.Status)
			}
			if p.Done > p.Total {
				t.Errorf("Done = %d exceeds Total = %d", p.Done, p.Total)
			}
		})
		if err != nil {
			t.Fatalf("Scan returned unexpected error: %v", err)
		}
		if report.Summary.Open != 20 || len(report.Results) != 20 {
			t.Fatalf("Summary = %+v, want all 20 ports open", report.Summary)
		}
		if got := report.Results[1].Attempts; got != 3 {
			t.Errorf("port 2 Attempts = %d, want 3", got)
		}
		if want := []results.Status{results.StatusTimeout, results.StatusOpen}; !slices.Equal(history, want) {
			t.Errorf("live results for port 2 = %v, want %v", history, want)
		}
	})
}

// Every retry is lost here, so only the sample at the end can reveal the loss.
func TestAdaptiveDetectsOverloadWhenEveryRetryIsLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lose := map[string]int{}
		for port := 1; port <= 40; port++ {
			lose[fmt.Sprintf("127.0.0.1:%d", port)] = 2
		}
		report, err := New(lossyDialer(lose), nil).Scan(t.Context(), simConfig(config.AlgorithmAdaptive, portRange(1, 100), 50))
		if err != nil {
			t.Fatalf("Scan returned unexpected error: %v", err)
		}
		if report.Summary.Open != 100 {
			t.Fatalf("Summary = %+v, want all 100 ports open", report.Summary)
		}
	})
}

func TestAdaptiveRechecksOnlyASampleOfFilteredPorts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		network := &simNetwork{rtt: time.Millisecond, filtered: func(port int) bool { return port > 100 }}
		report, err := New(network, nil).Scan(t.Context(), simConfig(config.AlgorithmAdaptive, portRange(1, 400), 50))
		if err != nil {
			t.Fatalf("Scan returned unexpected error: %v", err)
		}
		if want := (results.Summary{Closed: 100, Timeout: 300, Total: 400}); report.Summary != want {
			t.Fatalf("Summary = %+v, want %+v", report.Summary, want)
		}
		// 100 answers, 300 ports tried twice, and 10 sampled ports tried twice more.
		if got := network.packets.Load(); got != 100+300*2+10*2 {
			t.Errorf("sent %d packets, want 720", got)
		}
	})
}

func TestAdaptiveKeepsFirstResultWhenRecheckIsCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Port 1 proves loss at 1s. Port 2 times out twice, ending at 2s, and
		// the scan is stopped during its recheck.
		ctx, cancel := context.WithTimeout(t.Context(), 2050*time.Millisecond)
		defer cancel()
		dialer := lossyDialer(map[string]int{"127.0.0.1:1": 1, "127.0.0.1:2": 99})

		report, err := New(dialer, nil).Scan(ctx, simConfig(config.AlgorithmAdaptive, []int{1, 2}, 2))
		if err != nil {
			t.Fatalf("error = %v, want nil because both ports have a result", err)
		}
		if want := (results.Summary{Open: 1, Timeout: 1, Total: 2}); report.Summary != want {
			t.Fatalf("Summary = %+v, want %+v", report.Summary, want)
		}
		if elapsed := report.Duration; elapsed != 2050*time.Millisecond {
			t.Fatalf("scan ended after %s, want 2.05s, during the recheck", elapsed)
		}
	})
}

func TestWindowAIMD(t *testing.T) {
	w := newWindow(40)
	if w.size() != initialWindow {
		t.Fatalf("initial size = %d, want %d", w.size(), initialWindow)
	}
	for range 100 {
		w.increase()
	}
	if w.size() != 40 {
		t.Fatalf("size after growth = %d, want the limit 40", w.size())
	}

	w.decrease(50, 90)
	if w.size() != 20 {
		t.Fatalf("size after congestion = %d, want 20", w.size())
	}
	w.decrease(89, 95) // started before the decrease: same burst
	if w.size() != 20 {
		t.Fatalf("size after a second loss in the same burst = %d, want 20", w.size())
	}
	for range 20 {
		w.increase()
	}
	if w.size() > 21 {
		t.Fatalf("size grew to %d in one round, want additive increase", w.size())
	}
	for sequence := 100; sequence < 120; sequence++ {
		w.decrease(sequence, sequence+1)
	}
	if w.size() != 1 {
		t.Fatalf("size after repeated congestion = %d, want 1", w.size())
	}
}

func TestRTTEstimator(t *testing.T) {
	e := newRTTEstimator(time.Second)
	if got := e.timeout(1); got != time.Second {
		t.Fatalf("timeout before any sample = %s, want 1s", got)
	}
	e.observe(80 * time.Millisecond) // SRTT 80ms, RTTVAR 40ms
	if got := e.timeout(1); got != 240*time.Millisecond {
		t.Fatalf("timeout after one sample = %s, want 240ms", got)
	}
	if got := e.timeout(2); got != 480*time.Millisecond {
		t.Fatalf("timeout for the retry = %s, want 480ms", got)
	}
	if got := e.timeout(11); got != time.Second {
		t.Fatalf("timeout = %s, want it capped at 1s", got)
	}
	for range 200 {
		e.observe(time.Millisecond)
	}
	if got := e.timeout(1); got != minAdaptiveTimeout {
		t.Fatalf("timeout on a fast network = %s, want the minimum %s", got, minAdaptiveTimeout)
	}
	if got := newRTTEstimator(30 * time.Millisecond); got.min != 30*time.Millisecond {
		t.Fatalf("minimum = %s, must not exceed the configured timeout", got.min)
	}
}

// BenchmarkAlgorithms scans closed ports on the local machine.
func BenchmarkAlgorithms(b *testing.B) {
	for _, algorithm := range config.Algorithms() {
		b.Run(string(algorithm), func(b *testing.B) {
			cfg := simConfig(algorithm, portRange(47001, 47200), 50)
			for b.Loop() {
				if _, err := New(nil, nil).Scan(context.Background(), cfg); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
