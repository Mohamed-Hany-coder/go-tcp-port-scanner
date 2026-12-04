package scanner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

type stubConn struct {
	closed atomic.Bool
}

func (c *stubConn) Read([]byte) (int, error)         { return 0, nil }
func (c *stubConn) Write(b []byte) (int, error)      { return len(b), nil }
func (c *stubConn) Close() error                     { c.closed.Store(true); return nil }
func (c *stubConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c *stubConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c *stubConn) SetDeadline(time.Time) error      { return nil }
func (c *stubConn) SetReadDeadline(time.Time) error  { return nil }
func (c *stubConn) SetWriteDeadline(time.Time) error { return nil }

type timeoutNetError struct{}

func (timeoutNetError) Error() string   { return "i/o timeout" }
func (timeoutNetError) Timeout() bool   { return true }
func (timeoutNetError) Temporary() bool { return true }

type stubDialer struct {
	fn func(ctx context.Context, network, address string) (net.Conn, error)
}

func (d stubDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d.fn(ctx, network, address)
}

func TestProbeOpenClosesConnection(t *testing.T) {
	conn := &stubConn{}
	var capturedNetwork, capturedAddr string

	prober := NewProber(stubDialer{
		fn: func(ctx context.Context, network, address string) (net.Conn, error) {
			capturedNetwork = network
			capturedAddr = address
			return conn, nil
		},
	})

	res := prober.Probe(context.Background(), "127.0.0.1", 80, time.Second)
	if res.Status != results.StatusOpen {
		t.Fatalf("Status = %q, want %q", res.Status, results.StatusOpen)
	}
	if res.Port != 80 {
		t.Errorf("Port = %d, want 80", res.Port)
	}
	if res.Error != "" {
		t.Errorf("Error = %q, want empty", res.Error)
	}
	if capturedNetwork != "tcp" {
		t.Errorf("network = %q, want tcp", capturedNetwork)
	}
	if capturedAddr != "127.0.0.1:80" {
		t.Errorf("address = %q, want 127.0.0.1:80", capturedAddr)
	}
	if !conn.closed.Load() {
		t.Fatal("expected open connection to be closed immediately")
	}
}

func TestProbeIPv6AddressFormatting(t *testing.T) {
	var capturedAddr string
	prober := NewProber(stubDialer{
		fn: func(ctx context.Context, network, address string) (net.Conn, error) {
			capturedAddr = address
			return &stubConn{}, nil
		},
	})

	res := prober.Probe(context.Background(), "::1", 443, time.Second)
	if res.Status != results.StatusOpen {
		t.Fatalf("Status = %q, want %q", res.Status, results.StatusOpen)
	}
	if capturedAddr != "[::1]:443" {
		t.Fatalf("address = %q, want [::1]:443", capturedAddr)
	}
}

func TestProbeClassifications(t *testing.T) {
	tests := []struct {
		name       string
		dialErr    error
		wantStatus results.Status
		wantErrSet bool
	}{
		{
			name:       "explicit connection refused",
			dialErr:    fmt.Errorf("dial tcp: %w", syscall.ECONNREFUSED),
			wantStatus: results.StatusClosed,
			wantErrSet: false,
		},
		{
			name:       "context deadline exceeded",
			dialErr:    context.DeadlineExceeded,
			wantStatus: results.StatusTimeout,
			wantErrSet: true,
		},
		{
			name:       "net error timeout",
			dialErr:    &net.OpError{Op: "dial", Net: "tcp", Err: timeoutNetError{}},
			wantStatus: results.StatusTimeout,
			wantErrSet: true,
		},
		{
			name:       "other network error",
			dialErr:    errors.New("network is unreachable"),
			wantStatus: results.StatusError,
			wantErrSet: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prober := NewProber(stubDialer{
				fn: func(ctx context.Context, network, address string) (net.Conn, error) {
					return nil, tc.dialErr
				},
			})

			res := prober.Probe(context.Background(), "127.0.0.1", 8080, 100*time.Millisecond)
			if res.Status != tc.wantStatus {
				t.Fatalf("Status = %q, want %q (err=%q)", res.Status, tc.wantStatus, res.Error)
			}
			if tc.wantErrSet && res.Error == "" {
				t.Fatal("expected non-empty Error field")
			}
			if !tc.wantErrSet && res.Error != "" {
				t.Fatalf("expected empty Error field, got %q", res.Error)
			}
		})
	}
}

func TestProbeDeterministicTimeout(t *testing.T) {
	prober := NewProber(stubDialer{
		fn: func(ctx context.Context, network, address string) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})

	res := prober.Probe(context.Background(), "192.0.2.1", 80, 20*time.Millisecond)
	if res.Status != results.StatusTimeout {
		t.Fatalf("Status = %q, want %q", res.Status, results.StatusTimeout)
	}
	if res.Latency < 15*time.Millisecond {
		t.Fatalf("Latency = %s, expected around 20ms timeout", res.Latency)
	}
}

func TestProbeCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	called := false
	prober := NewProber(stubDialer{
		fn: func(ctx context.Context, network, address string) (net.Conn, error) {
			called = true
			return nil, nil
		},
	})

	res := prober.Probe(ctx, "127.0.0.1", 80, time.Second)
	if called {
		t.Fatal("expected dialer not to be called when parent context is already canceled")
	}
	if res.Status != results.StatusCanceled {
		t.Fatalf("Status = %q, want %q", res.Status, results.StatusCanceled)
	}
}

func TestProbeLocalListenerAndRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind local listener: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	// Accept loop so the OS completes connections cleanly until listener closes.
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

	prober := NewProber(nil)

	openRes := prober.Probe(context.Background(), "127.0.0.1", port, time.Second)
	if openRes.Status != results.StatusOpen {
		_ = ln.Close()
		<-done
		t.Fatalf("expected OPEN on active listener port %d, got %q (err=%q)", port, openRes.Status, openRes.Error)
	}

	_ = ln.Close()
	<-done

	closedRes := prober.Probe(context.Background(), "127.0.0.1", port, time.Second)
	if closedRes.Status != results.StatusClosed {
		t.Fatalf("expected CLOSED after closing listener on port %d, got %q (err=%q)", port, closedRes.Status, closedRes.Error)
	}
}
