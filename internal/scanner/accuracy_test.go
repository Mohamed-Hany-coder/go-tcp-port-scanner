package scanner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

// nonLoopbackIPv4 returns an address of this machine outside 127.0.0.0/8.
func nonLoopbackIPv4(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skipf("cannot list interface addresses: %v", err)
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if ok && ipNet.IP.To4() != nil && ipNet.IP.IsGlobalUnicast() {
			return ipNet.IP.String()
		}
	}
	t.Skip("no non-loopback IPv4 address available")
	return ""
}

// Windows used to need about two seconds to report a refused connection to any
// non-loopback address, so closed ports were misreported as TIMEOUT.
func TestProbeClosedPortOnNonLoopbackAddress(t *testing.T) {
	host := nonLoopbackIPv4(t)
	port := getUnusedLocalPort(t)

	res := NewProber(nil).Probe(context.Background(), host, port, time.Second)
	if res.Status != results.StatusClosed {
		t.Fatalf("Status = %q after %s, want CLOSED (err=%q)", res.Status, res.Latency, res.Error)
	}
}

func TestProbeWithRetry(t *testing.T) {
	otherErr := errors.New("some other failure")
	tests := []struct {
		name         string
		errs         []error // outcome per attempt; nil means connected
		retries      int
		wantStatus   results.Status
		wantAttempts int
	}{
		{"lost packet then open", []error{context.DeadlineExceeded, nil}, 1, results.StatusOpen, 2},
		{"always times out", []error{context.DeadlineExceeded}, 2, results.StatusTimeout, 3},
		{"retries disabled", []error{context.DeadlineExceeded, nil}, 0, results.StatusTimeout, 1},
		{"open is not retried", []error{nil}, 3, results.StatusOpen, 1},
		{"other errors are not retried", []error{otherErr, nil}, 3, results.StatusError, 1},
		{"local shortage then open", []error{resourceLimitErr, nil}, 1, results.StatusOpen, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			prober := NewProber(stubDialer{fn: func(context.Context, string, string) (net.Conn, error) {
				i := min(int(calls.Add(1))-1, len(tc.errs)-1)
				if err := tc.errs[i]; err != nil {
					return nil, err
				}
				return &stubConn{}, nil
			}})

			res := prober.ProbeWithRetry(context.Background(), "127.0.0.1", 80, time.Second, tc.retries)
			if res.Status != tc.wantStatus {
				t.Errorf("Status = %q, want %q", res.Status, tc.wantStatus)
			}
			if res.Attempts != tc.wantAttempts || int(calls.Load()) != tc.wantAttempts {
				t.Errorf("Attempts = %d, dials = %d, want %d", res.Attempts, calls.Load(), tc.wantAttempts)
			}
		})
	}
}

func TestProbePlatformErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus results.Status
	}{
		{"host unreachable", hostUnreachableErr, results.StatusUnreachable},
		{"network unreachable", netUnreachableErr, results.StatusUnreachable},
		{"operating system timeout", osTimeoutErr, results.StatusTimeout},
		{"local resource limit", resourceLimitErr, results.StatusError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prober := NewProber(stubDialer{fn: func(context.Context, string, string) (net.Conn, error) {
				return nil, fmt.Errorf("dial tcp: %w", tc.err)
			}})
			res := prober.Probe(context.Background(), "127.0.0.1", 80, time.Second)
			if res.Status != tc.wantStatus {
				t.Fatalf("Status = %q, want %q", res.Status, tc.wantStatus)
			}
			isLocal := strings.Contains(res.Error, "local resource limit")
			if wantLocal := tc.wantStatus == results.StatusError; isLocal != wantLocal {
				t.Fatalf("Error = %q, mentions local limit = %v, want %v", res.Error, isLocal, wantLocal)
			}
		})
	}
}

func cancelConfig(ports ...int) config.Config {
	return config.Config{
		Host: "127.0.0.1", PortsSpec: "test", Ports: ports,
		Timeout: time.Second, Workers: 1, Retries: 1, Format: config.FormatText,
	}
}

func TestScanCanceledMidwayReportsEveryPort(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dialer := stubDialer{fn: func(ctx context.Context, _, address string) (net.Conn, error) {
		if address == "127.0.0.1:2" {
			cancel()
			return nil, ctx.Err()
		}
		return &stubConn{}, nil
	}}

	report, err := New(dialer, nil).Scan(ctx, cancelConfig(1, 2, 3, 4))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if len(report.Results) != 4 {
		t.Fatalf("len(Results) = %d, want all 4 requested ports", len(report.Results))
	}
	if s := report.Summary; s.Open != 1 || s.Total != 1 || s.Canceled != 3 {
		t.Fatalf("Summary = %+v, want 1 open, 1 scanned, 3 canceled", s)
	}
}

func TestScanCanceledAfterLastPortIsComplete(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dialer := stubDialer{fn: func(context.Context, string, string) (net.Conn, error) {
		cancel()
		return &stubConn{}, nil
	}}

	report, err := New(dialer, nil).Scan(ctx, cancelConfig(1))
	if err != nil {
		t.Fatalf("error = %v, want nil because every port was scanned", err)
	}
	if report.Summary.Open != 1 || report.Summary.Canceled != 0 {
		t.Fatalf("unexpected Summary: %+v", report.Summary)
	}
}

func TestScanOverallDeadlineIsNotPortTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	dialer := stubDialer{fn: func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}

	report, err := New(dialer, nil).Scan(ctx, cancelConfig(1, 2))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	if s := report.Summary; s.Timeout != 0 || s.Canceled != 2 {
		t.Fatalf("Summary = %+v, want 2 canceled and no timeouts", s)
	}
}

func TestScanCanceledDuringDNSReportsEveryPort(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resolver := stubResolver{fn: func(ctx context.Context, _ string) ([]net.IPAddr, error) {
		cancel()
		return nil, ctx.Err()
	}}
	cfg := cancelConfig(1, 2)
	cfg.Host = "slow.local"

	report, err := New(nil, resolver).Scan(ctx, cfg)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if report.Target != "slow.local" || report.Summary.Canceled != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestProbeRedialsWhenOSGivesUpEarly(t *testing.T) {
	var calls atomic.Int32
	prober := NewProber(stubDialer{fn: func(context.Context, string, string) (net.Conn, error) {
		if calls.Add(1) == 1 {
			time.Sleep(minRedialWait + 50*time.Millisecond)
			return nil, osTimeoutErr
		}
		return &stubConn{}, nil
	}})

	res := prober.Probe(context.Background(), "127.0.0.1", 80, 10*time.Second)
	if res.Status != results.StatusOpen || calls.Load() != 2 {
		t.Fatalf("Status = %q after %d dials, want OPEN after 2", res.Status, calls.Load())
	}
}
