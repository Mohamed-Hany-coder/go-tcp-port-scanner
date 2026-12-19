package scanner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

// resourceBackoff is the base pause before retrying after this machine ran out
// of sockets or local ports. It doubles on every further attempt.
const resourceBackoff = 100 * time.Millisecond

// minRedialWait guards the redial loop in probe against spinning if the
// operating system reports a timeout without having waited.
const minRedialWait = 500 * time.Millisecond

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
// the platform default dialer is used.
func NewProber(dialer Dialer) *Prober {
	if dialer == nil {
		dialer = newDefaultDialer()
	}
	return &Prober{dialer: dialer}
}

// ProbeWithRetry probes a port and repeats the attempt up to retries extra times
// when the outcome is inconclusive: a timeout, which may be a lost packet, or a
// local resource shortage, which may clear after a short pause. Definite answers
// are returned immediately. Latency describes the last attempt only.
func (p *Prober) ProbeWithRetry(ctx context.Context, host string, port int, timeout time.Duration, retries int) results.PortResult {
	if ctx == nil {
		ctx = context.Background()
	}
	res, _ := p.probeWithRetry(ctx, host, port, func(int) time.Duration { return timeout }, retries)
	return res
}

// probeWithRetry is ProbeWithRetry with a timeout chosen separately for each
// attempt. It also returns the dial error of the last attempt.
func (p *Prober) probeWithRetry(ctx context.Context, host string, port int, timeoutFor timeoutFunc, retries int) (results.PortResult, error) {
	for attempt := 1; ; attempt++ {
		res, err := p.probe(ctx, host, port, timeoutFor(attempt))
		res.Attempts = attempt

		outOfResources := res.Status == results.StatusError && isResourceLimit(err)
		if attempt > retries || (res.Status != results.StatusTimeout && !outOfResources) {
			return res, err
		}

		if outOfResources {
			select {
			case <-time.After(resourceBackoff << (attempt - 1)):
			case <-ctx.Done():
			}
		}
		if ctx.Err() != nil {
			// Keep the real outcome already observed instead of discarding it.
			return res, err
		}
	}
}

// Probe attempts a TCP connection to host:port within timeout and returns a
// classified PortResult with measured latency.
func (p *Prober) Probe(ctx context.Context, host string, port int, timeout time.Duration) results.PortResult {
	if ctx == nil {
		ctx = context.Background()
	}
	res, _ := p.probe(ctx, host, port, timeout)
	res.Attempts = 1
	return res
}

// probe performs one attempt and also returns the underlying dial error.
func (p *Prober) probe(ctx context.Context, host string, port int, timeout time.Duration) (results.PortResult, error) {
	if err := ctx.Err(); err != nil {
		return canceledResult(port, err), err
	}

	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	address := net.JoinHostPort(host, strconv.Itoa(port))
	begin := time.Now()

	var conn net.Conn
	var err error
	var latency time.Duration
	for {
		start := time.Now()
		conn, err = p.dialer.DialContext(attemptCtx, "tcp", address)
		latency = time.Since(start)

		// The operating system may stop waiting before the requested timeout
		// (Windows does after about three seconds). Use the remaining time.
		gaveUpEarly := err != nil && isOSTimeout(err) && attemptCtx.Err() == nil
		if !gaveUpEarly || latency < minRedialWait {
			break
		}
	}

	if err == nil {
		_ = conn.Close()
		return results.PortResult{
			Port:    port,
			Status:  results.StatusOpen,
			Latency: latency,
		}, nil
	}

	status := classifyError(ctx, attemptCtx, err)
	if status == results.StatusTimeout {
		latency = time.Since(begin)
	}
	res := results.PortResult{
		Port:    port,
		Status:  status,
		Latency: latency,
	}
	switch {
	case status == results.StatusClosed:
		// A refused connection is a normal outcome, not an error.
	case status == results.StatusError && isResourceLimit(err):
		res.Error = fmt.Sprintf("local resource limit, try fewer workers: %v", err)
	default:
		res.Error = err.Error()
	}
	return res, err
}

// canceledResult describes a port that was not probed because the scan stopped.
func canceledResult(port int, err error) results.PortResult {
	return results.PortResult{
		Port:   port,
		Status: results.StatusCanceled,
		Error:  err.Error(),
	}
}

func classifyError(parentCtx, attemptCtx context.Context, err error) results.Status {
	// Definite answers from the network stay valid even if the scan is stopping.
	if isConnRefused(err) {
		return results.StatusClosed
	}
	if isUnreachable(err) {
		return results.StatusUnreachable
	}

	// The whole scan ended, whether by a signal or an overall deadline.
	if parentCtx.Err() != nil || errors.Is(err, context.Canceled) {
		return results.StatusCanceled
	}

	if errors.Is(attemptCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return results.StatusTimeout
	}

	var netErr net.Error
	if isOSTimeout(err) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return results.StatusTimeout
	}

	return results.StatusError
}
