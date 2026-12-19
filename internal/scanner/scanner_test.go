package scanner

import (
	"context"
	"errors"
	"net"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

type stubResolver struct {
	fn func(ctx context.Context, host string) ([]net.IPAddr, error)
}

func (r stubResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return r.fn(ctx, host)
}

func startTestListener(t *testing.T) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start local listener: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	cleanup := func() {
		_ = ln.Close()
		<-done
	}
	return port, cleanup
}

func getUnusedLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve temporary port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestScannerMultiplePortsLocalListeners(t *testing.T) {
	open1, stop1 := startTestListener(t)
	defer stop1()
	open2, stop2 := startTestListener(t)
	defer stop2()

	closed1 := getUnusedLocalPort(t)
	closed2 := getUnusedLocalPort(t)

	cfg := config.Config{
		Host:      "127.0.0.1",
		PortsSpec: "mixed",
		Ports:     []int{closed2, open2, closed1, open1},
		Timeout:   time.Second,
		Workers:   4,
		Format:    config.FormatText,
	}

	s := New(nil, nil)
	report, err := s.Scan(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Scan returned unexpected error: %v", err)
	}

	if report.Target != "127.0.0.1" {
		t.Errorf("Target = %q, want 127.0.0.1", report.Target)
	}
	if report.ResolvedIP != "127.0.0.1" {
		t.Errorf("ResolvedIP = %q, want 127.0.0.1", report.ResolvedIP)
	}
	if len(report.Results) != 4 {
		t.Fatalf("len(Results) = %d, want 4", len(report.Results))
	}

	// Results must be sorted ascending by port number.
	for i := 1; i < len(report.Results); i++ {
		if report.Results[i-1].Port >= report.Results[i].Port {
			t.Fatalf("results not strictly sorted ascending: %+v", report.Results)
		}
	}

	if report.Summary.Open != 2 || report.Summary.Closed != 2 || report.Summary.Total != 4 {
		t.Fatalf("unexpected Summary: %+v", report.Summary)
	}
}

func TestScannerWorkerPoolConcurrencyLimit(t *testing.T) {
	const (
		totalPorts  = 24
		workerLimit = 4
	)

	var active atomic.Int32
	var maxActive atomic.Int32

	dialer := stubDialer{
		fn: func(ctx context.Context, network, address string) (net.Conn, error) {
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			active.Add(-1)
			return &stubConn{}, nil
		},
	}

	portList := make([]int, totalPorts)
	for i := range totalPorts {
		portList[i] = 8000 + i
	}

	cfg := config.Config{
		Host:      "127.0.0.1",
		PortsSpec: "8000-8023",
		Ports:     portList,
		Timeout:   time.Second,
		Workers:   workerLimit,
		Format:    config.FormatText,
	}

	s := New(dialer, nil)
	report, err := s.Scan(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Scan returned unexpected error: %v", err)
	}

	if report.Summary.Open != totalPorts || report.Summary.Total != totalPorts {
		t.Fatalf("unexpected summary: %+v", report.Summary)
	}
	if got := maxActive.Load(); got > workerLimit {
		t.Fatalf("max concurrent probes = %d, exceeded worker limit %d", got, workerLimit)
	}
	if got := maxActive.Load(); got < 2 {
		t.Fatalf("max concurrent probes = %d, expected concurrent execution", got)
	}
	if active.Load() != 0 {
		t.Fatalf("active probes remaining after Scan = %d, want 0", active.Load())
	}
}

func TestScannerContextCancellationAndNoLeak(t *testing.T) {
	baselineGoroutines := runtime.NumGoroutine()

	var inFlight atomic.Int32
	dialer := stubDialer{
		fn: func(ctx context.Context, network, address string) (net.Conn, error) {
			inFlight.Add(1)
			defer inFlight.Add(-1)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}

	portList := make([]int, 50)
	for i := range portList {
		portList[i] = 1000 + i
	}

	cfg := config.Config{
		Host:      "127.0.0.1",
		PortsSpec: "1000-1049",
		Ports:     portList,
		Timeout:   5 * time.Second,
		Workers:   5,
		Format:    config.FormatText,
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()

	s := New(dialer, nil)
	report, err := s.Scan(ctx, cfg)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Scan error = %v, want context.Canceled", err)
	}
	if inFlight.Load() != 0 {
		t.Fatalf("in-flight dials after Scan returned = %d, want 0", inFlight.Load())
	}
	if len(report.Results) != len(portList) {
		t.Fatalf("len(Results) = %d, want every requested port (%d)", len(report.Results), len(portList))
	}
	if report.Summary.Total != 0 || report.Summary.Canceled != len(portList) {
		t.Fatalf("Summary = %+v, want 0 scanned and %d canceled", report.Summary, len(portList))
	}
	for _, r := range report.Results {
		if r.Status != results.StatusCanceled {
			t.Errorf("port %d status = %q, want %q", r.Port, r.Status, results.StatusCanceled)
		}
	}

	// Allow runtime scheduler a brief moment to reclaim exited goroutines.
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baselineGoroutines+1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if current := runtime.NumGoroutine(); current > baselineGoroutines+2 {
		t.Fatalf("goroutine count grew from %d to %d (possible leak)", baselineGoroutines, current)
	}
}

func TestScannerDNSFailureSkipsProbes(t *testing.T) {
	var dialCalls atomic.Int32
	dialer := stubDialer{
		fn: func(ctx context.Context, network, address string) (net.Conn, error) {
			dialCalls.Add(1)
			return &stubConn{}, nil
		},
	}
	resolver := stubResolver{
		fn: func(ctx context.Context, host string) ([]net.IPAddr, error) {
			return nil, errors.New("no such host")
		},
	}

	cfg := config.Config{
		Host:      "invalid.local",
		PortsSpec: "80,443",
		Ports:     []int{80, 443},
		Timeout:   time.Second,
		Workers:   2,
		Format:    config.FormatText,
	}

	s := New(dialer, resolver)
	_, err := s.Scan(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected DNS resolution error, got nil")
	}
	if dialCalls.Load() != 0 {
		t.Fatalf("dialer was called %d times despite DNS failure", dialCalls.Load())
	}
}

func TestScannerHostnameResolution(t *testing.T) {
	openPort, stop := startTestListener(t)
	defer stop()

	resolver := stubResolver{
		fn: func(ctx context.Context, host string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: net.ParseIP("::1")},
				{IP: net.ParseIP("127.0.0.1")},
			}, nil
		},
	}

	cfg := config.Config{
		Host:      "scanner.local",
		PortsSpec: "single",
		Ports:     []int{openPort},
		Timeout:   time.Second,
		Workers:   1,
		Format:    config.FormatText,
	}

	s := New(nil, resolver)
	report, err := s.Scan(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Scan returned unexpected error: %v", err)
	}
	if report.ResolvedIP != "127.0.0.1" {
		t.Fatalf("ResolvedIP = %q, want 127.0.0.1", report.ResolvedIP)
	}
	if report.Summary.Open != 1 {
		t.Fatalf("Summary.Open = %d, want 1", report.Summary.Open)
	}
}

func TestScannerInvalidConfig(t *testing.T) {
	s := New(nil, nil)
	_, err := s.Scan(context.Background(), config.Config{})
	if err == nil {
		t.Fatal("expected error for invalid config, got nil")
	}
}

func TestScannerNilContextAndEdgeCases(t *testing.T) {
	t.Run("nil context in Scan and Probe", func(t *testing.T) {
		openPort, stop := startTestListener(t)
		defer stop()

		cfg := config.Config{
			Host:      "127.0.0.1",
			PortsSpec: "single",
			Ports:     []int{openPort},
			Timeout:   time.Second,
			Workers:   1,
			Format:    config.FormatText,
		}
		s := New(nil, nil)
		//nolint:staticcheck // intentionally verifying nil context fallback behavior
		report, err := s.Scan(nil, cfg)
		if err != nil {
			t.Fatalf("Scan(nil, cfg) returned unexpected error: %v", err)
		}
		if report.Summary.Open != 1 {
			t.Fatalf("Summary.Open = %d, want 1", report.Summary.Open)
		}

		//nolint:staticcheck // intentionally verifying nil context fallback behavior
		res := NewProber(nil).Probe(nil, "127.0.0.1", openPort, time.Second)
		if res.Status != results.StatusOpen {
			t.Fatalf("Probe(nil, ...) status = %q, want OPEN", res.Status)
		}
	})

	t.Run("resolver returns empty IP slice", func(t *testing.T) {
		resolver := stubResolver{
			fn: func(ctx context.Context, host string) ([]net.IPAddr, error) {
				return nil, nil
			},
		}
		cfg := config.Config{
			Host:      "empty.local",
			PortsSpec: "80",
			Ports:     []int{80},
			Timeout:   time.Second,
			Workers:   1,
			Format:    config.FormatText,
		}
		_, err := New(nil, resolver).Scan(context.Background(), cfg)
		if err == nil {
			t.Fatal("expected error when resolver returns no IP addresses")
		}
	})

	t.Run("resolver returns IPv6 only", func(t *testing.T) {
		var dialedAddr string
		dialer := stubDialer{
			fn: func(ctx context.Context, network, address string) (net.Conn, error) {
				dialedAddr = address
				return &stubConn{}, nil
			},
		}
		resolver := stubResolver{
			fn: func(ctx context.Context, host string) ([]net.IPAddr, error) {
				return []net.IPAddr{{IP: net.ParseIP("::1")}}, nil
			},
		}
		cfg := config.Config{
			Host:      "ipv6only.local",
			PortsSpec: "443",
			Ports:     []int{443},
			Timeout:   time.Second,
			Workers:   1,
			Format:    config.FormatText,
		}
		report, err := New(dialer, resolver).Scan(context.Background(), cfg)
		if err != nil {
			t.Fatalf("Scan returned unexpected error: %v", err)
		}
		if report.ResolvedIP != "::1" {
			t.Errorf("ResolvedIP = %q, want ::1", report.ResolvedIP)
		}
		if dialedAddr != "[::1]:443" {
			t.Errorf("dialedAddr = %q, want [::1]:443", dialedAddr)
		}
	})
}
