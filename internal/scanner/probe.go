package scanner

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

// Dialer abstracts context-aware network dialing so unit tests can inject
// deterministic connection behaviors without external network calls.
type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// Prober performs individual TCP port probes and classifies outcomes.
type Prober struct {
	dialer Dialer
}

// NewProber creates a Prober using the provided Dialer. If dialer is nil,
// a standard net.Dialer is used.
func NewProber(dialer Dialer) *Prober {
	if dialer == nil {
		dialer = &net.Dialer{}
	}
	return &Prober{dialer: dialer}
}

// Probe attempts a TCP connection to host:port within timeout and returns a
// classified PortResult with measured latency.
func (p *Prober) Probe(ctx context.Context, host string, port int, timeout time.Duration) results.PortResult {
	if ctx == nil {
		ctx = context.Background()
	}

	if err := ctx.Err(); err != nil {
		return results.PortResult{
			Port:   port,
			Status: classifyContextErr(err),
			Error:  err.Error(),
		}
	}

	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	address := net.JoinHostPort(host, strconv.Itoa(port))
	start := time.Now()
	conn, err := p.dialer.DialContext(attemptCtx, "tcp", address)
	latency := time.Since(start)

	if err == nil {
		_ = conn.Close()
		return results.PortResult{
			Port:    port,
			Status:  results.StatusOpen,
			Latency: latency,
		}
	}

	status := classifyError(ctx, attemptCtx, err)
	res := results.PortResult{
		Port:    port,
		Status:  status,
		Latency: latency,
	}
	if status != results.StatusClosed {
		res.Error = err.Error()
	}
	return res
}

func classifyContextErr(err error) results.Status {
	if errors.Is(err, context.DeadlineExceeded) {
		return results.StatusTimeout
	}
	return results.StatusCanceled
}

func classifyError(parentCtx, attemptCtx context.Context, err error) results.Status {
	if errors.Is(parentCtx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return results.StatusCanceled
	}

	if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return results.StatusTimeout
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return results.StatusTimeout
	}

	if isConnRefused(err) {
		return results.StatusClosed
	}

	return results.StatusError
}
