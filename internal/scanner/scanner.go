package scanner

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

// Resolver abstracts DNS lookups so hostname resolution can be tested
// deterministically without external network dependencies.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// Scanner coordinates target resolution and bounded concurrent TCP probing.
type Scanner struct {
	prober   *Prober
	resolver Resolver
}

// New constructs a Scanner with optional custom Dialer and Resolver.
// Nil dependencies fall back to standard library defaults.
func New(dialer Dialer, resolver Resolver) *Scanner {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return &Scanner{
		prober:   NewProber(dialer),
		resolver: resolver,
	}
}

// Scan executes a bounded concurrent TCP Connect scan for every port in cfg.Ports
// and returns a sorted Report with aggregated summary statistics.
//
// If ctx ends early, the context error is returned together with a Report that
// still lists every requested port: ports that were not probed are CANCELED.
func (s *Scanner) Scan(ctx context.Context, cfg config.Config) (results.Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	if err := cfg.Validate(); err != nil {
		return results.Report{}, fmt.Errorf("invalid scan configuration: %w", err)
	}

	startedAt := time.Now()
	dialHost, resolvedIP, err := s.resolveTarget(ctx, cfg.Host)
	if err != nil {
		if ctx.Err() != nil {
			return buildReport(cfg, "", startedAt, markUnscanned(nil, cfg.Ports, ctx.Err())), ctx.Err()
		}
		return results.Report{}, err
	}

	workerCount := min(cfg.Workers, len(cfg.Ports))
	jobs := make(chan int, workerCount)
	resultsCh := make(chan results.PortResult, workerCount)

	// Producer feeds ports into the bounded jobs channel and stops immediately if canceled.
	go func() {
		defer close(jobs)
		for _, port := range cfg.Ports {
			select {
			case jobs <- port:
			case <-ctx.Done():
				return
			}
		}
	}()

	var wg sync.WaitGroup
	wg.Add(workerCount)
	for range workerCount {
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case port, ok := <-jobs:
					if !ok {
						return
					}
					resultsCh <- s.prober.ProbeWithRetry(ctx, dialHost, port, cfg.Timeout, cfg.Retries)
				}
			}
		}()
	}

	// Close resultsCh only after every worker goroutine has exited.
	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	collected := make([]results.PortResult, 0, len(cfg.Ports))
	for res := range resultsCh {
		collected = append(collected, res)
	}

	ctxErr := ctx.Err()
	if ctxErr != nil {
		collected = markUnscanned(collected, cfg.Ports, ctxErr)
	}

	report := buildReport(cfg, resolvedIP, startedAt, collected)
	// A cancellation that arrives after the last port finished changed nothing.
	if report.Summary.Canceled > 0 {
		return report, ctxErr
	}
	return report, nil
}

// markUnscanned appends a CANCELED result for every requested port that has none.
func markUnscanned(collected []results.PortResult, requested []int, err error) []results.PortResult {
	seen := make(map[int]struct{}, len(collected))
	for _, r := range collected {
		seen[r.Port] = struct{}{}
	}
	for _, port := range requested {
		if _, ok := seen[port]; !ok {
			seen[port] = struct{}{}
			collected = append(collected, canceledResult(port, err))
		}
	}
	return collected
}

func buildReport(cfg config.Config, resolvedIP string, startedAt time.Time, collected []results.PortResult) results.Report {
	results.SortResults(collected)
	return results.Report{
		Target:     cfg.Host,
		ResolvedIP: resolvedIP,
		PortsSpec:  cfg.PortsSpec,
		Workers:    cfg.Workers,
		Timeout:    cfg.Timeout,
		Retries:    cfg.Retries,
		StartedAt:  startedAt,
		Duration:   time.Since(startedAt),
		Results:    collected,
		Summary:    results.CalculateSummary(collected),
	}
}

func (s *Scanner) resolveTarget(ctx context.Context, host string) (string, string, error) {
	if _, err := netip.ParseAddr(host); err == nil {
		return host, host, nil
	}

	addrs, err := s.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return "", "", fmt.Errorf("resolve host %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return "", "", fmt.Errorf("resolve host %q: no IP addresses returned", host)
	}

	ip := pickPreferredIP(addrs)
	return ip, ip, nil
}

func pickPreferredIP(addrs []net.IPAddr) string {
	for _, addr := range addrs {
		if addr.IP.To4() != nil {
			return addr.String()
		}
	}
	return addrs[0].String()
}
