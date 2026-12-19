package scanner

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/ports"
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

// Progress describes one finished port and the state of the scan at that moment.
type Progress struct {
	Result  results.PortResult
	Done    int           // ports finished so far
	Total   int           // ports requested
	Active  int           // probes running now
	Limit   int           // probes the algorithm currently allows at once
	Timeout time.Duration // time currently allowed for a first attempt
	Elapsed time.Duration
}

// Observer receives live results in the order ports finish. Calls never overlap.
// A port can appear a second time when the adaptive algorithm rechecks it; the
// newer result replaces the older one and Done does not increase.
// It must return quickly, because the scan waits for it.
type Observer func(Progress)

// Scan runs ScanLive without live results.
func (s *Scanner) Scan(ctx context.Context, cfg config.Config) (results.Report, error) {
	return s.ScanLive(ctx, cfg, nil)
}

// ScanLive executes a TCP Connect scan for every port in cfg.Ports with the
// configured algorithm, reports each finished port to observe (which may be nil),
// and returns a sorted Report with aggregated summary statistics.
//
// If ctx ends early, the context error is returned together with a Report that
// still lists every requested port: ports that were not probed are CANCELED.
// Those ports are not sent to observe.
func (s *Scanner) ScanLive(ctx context.Context, cfg config.Config, observe Observer) (results.Report, error) {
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

	workers := min(cfg.Workers, len(cfg.Ports))
	resultsCh := make(chan results.PortResult, workers)
	r := &run{
		ctx:     ctx,
		ports:   orderPorts(cfg.Ports, cfg.Order),
		workers: workers,
		timeout: cfg.Timeout,
		probePort: func(port int, timeoutFor timeoutFunc) (results.PortResult, error) {
			return s.prober.probeWithRetry(ctx, dialHost, port, timeoutFor, cfg.Retries)
		},
		resultsCh: resultsCh,
	}
	r.waitPerPort.Store(int64(cfg.Timeout))

	// A strategy returns only after its last probe, so closing here is safe.
	go func() {
		defer close(resultsCh)
		strategyFor(cfg.Algorithm)(r)
	}()

	collected := make([]results.PortResult, 0, len(cfg.Ports))
	position := make(map[int]int, len(cfg.Ports)) // index in collected by port
	for res := range resultsCh {
		if i, ok := position[res.Port]; ok {
			collected[i] = res // a recheck replaced the earlier result
		} else {
			position[res.Port] = len(collected)
			collected = append(collected, res)
		}
		if observe != nil && res.Status != results.StatusCanceled {
			observe(Progress{
				Result:  res,
				Done:    len(collected),
				Total:   len(cfg.Ports),
				Active:  int(r.active.Load()),
				Limit:   int(r.limit.Load()),
				Timeout: time.Duration(r.waitPerPort.Load()),
				Elapsed: time.Since(startedAt),
			})
		}
	}

	ctxErr := ctx.Err()
	if ctxErr != nil {
		collected = markUnscanned(collected, cfg.Ports, ctxErr)
	}

	report := buildReport(cfg, resolvedIP, startedAt, collected)
	report.PeakConcurrency = int(r.peak.Load())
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
		Algorithm:  string(cmp.Or(cfg.Algorithm, config.DefaultAlgorithm)),
		Order:      string(cmp.Or(cfg.Order, config.DefaultOrder)),
		StartedAt:  startedAt,
		Duration:   time.Since(startedAt),
		Results:    collected,
		Summary:    results.CalculateSummary(collected),
	}
}

// orderPorts returns the ports in probing order without changing list.
func orderPorts(list []int, order config.PortOrder) []int {
	switch order {
	case config.OrderRandom:
		return ports.Shuffled(list, nil)
	case config.OrderCommon:
		return ports.CommonFirst(list)
	default:
		return slices.Clone(list)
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
