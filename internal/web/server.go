// Package web serves the graphical interface on the local machine.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/ports"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/scanner"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/simnet"
)

//go:embed static
var staticFiles embed.FS

const (
	maxWorkers   = 1000
	minTimeoutMS = 10
	maxTimeoutMS = 60_000
	maxBodyBytes = 1 << 20

	// flushInterval is how often live results are sent to the browser.
	flushInterval = 50 * time.Millisecond
	// busyWait lets a scan that was just stopped finish before the next starts.
	busyWait = 3 * time.Second
)

// Listen opens a listener on address, which must be a loopback address: anyone
// who can reach the interface can start scans from this machine.
func Listen(address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("invalid address %q: %w", address, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("address %q is not local: use 127.0.0.1", address)
	}
	return net.Listen("tcp", address)
}

// Serve runs the interface on listener until ctx ends, which also stops any
// running scan.
func Serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{
		Handler:           NewHandler(listener.Addr()),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}

// NewHandler returns the interface's HTTP handler. Only requests addressed to
// the local machine at the port of address are accepted.
func NewHandler(address net.Addr) http.Handler {
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // The directory is embedded, so this cannot happen.
	}
	s := &server{slot: make(chan struct{}, 1)}

	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/options", s.options)
	mux.HandleFunc("POST /api/scan", s.scan)

	// Blocks other websites from starting scans through the user's browser.
	protected := http.NewCrossOriginProtection().Handler(mux)
	return secure(address, protected)
}

// secure rejects unexpected Host headers, which stops DNS rebinding attacks, and
// adds defensive response headers.
func secure(address net.Addr, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(address.String())
	allowed := map[string]bool{
		net.JoinHostPort("127.0.0.1", port): true,
		net.JoinHostPort("localhost", port): true,
		net.JoinHostPort("::1", port):       true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type server struct {
	slot chan struct{} // holds one token while a scan runs
}

type algorithmInfo struct {
	ID          config.Algorithm `json:"id"`
	Description string           `json:"description"`
}

var algorithmDescriptions = map[config.Algorithm]string{
	config.AlgorithmSequential: "One port at a time. Simple and slow.",
	config.AlgorithmBatch:      "Starts a group and waits for all of it.",
	config.AlgorithmPool:       "Workers share one queue, so none sits idle.",
	config.AlgorithmAdaptive:   "Adjusts speed and timeout to the network.",
}

func (s *server) options(w http.ResponseWriter, _ *http.Request) {
	algorithms := make([]algorithmInfo, 0, len(algorithmDescriptions))
	for _, id := range config.Algorithms() {
		algorithms = append(algorithms, algorithmInfo{id, algorithmDescriptions[id]})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"algorithms":  algorithms,
		"orders":      config.PortOrders(),
		"scenarios":   simnet.Scenarios(),
		"services":    ports.Services(),
		"commonPorts": ports.Common(),
		"defaults": map[string]any{
			"algorithm": config.DefaultAlgorithm,
			"order":     config.DefaultOrder,
			"workers":   config.DefaultWorkers,
			"retries":   config.DefaultRetries,
			"timeoutMs": config.DefaultTimeout.Milliseconds(),
		},
		"limits": map[string]int{
			"workers":      maxWorkers,
			"retries":      config.MaxRetries,
			"minTimeoutMs": minTimeoutMS,
			"maxTimeoutMs": maxTimeoutMS,
		},
	})
}

type scanRequest struct {
	Host      string           `json:"host"`
	Simulate  string           `json:"simulate"` // scenario ID; replaces host
	Ports     string           `json:"ports"`
	Algorithm config.Algorithm `json:"algorithm"`
	Order     config.PortOrder `json:"order"`
	Workers   int              `json:"workers"`
	TimeoutMS int              `json:"timeoutMs"`
	Retries   int              `json:"retries"`
}

// prepare validates the request and returns what is needed to run it.
func (req scanRequest) prepare() (*scanner.Scanner, config.Config, error) {
	parsed, err := ports.Parse(req.Ports)
	if err != nil {
		return nil, config.Config{}, err
	}
	if req.Workers > maxWorkers {
		return nil, config.Config{}, fmt.Errorf("workers must be at most %d, got %d", maxWorkers, req.Workers)
	}
	if req.TimeoutMS < minTimeoutMS || req.TimeoutMS > maxTimeoutMS {
		return nil, config.Config{}, fmt.Errorf("timeout must be between %d and %d ms, got %d", minTimeoutMS, maxTimeoutMS, req.TimeoutMS)
	}

	cfg := config.DefaultConfig()
	cfg.Host = req.Host
	cfg.PortsSpec = req.Ports
	cfg.Ports = parsed
	cfg.Algorithm = req.Algorithm
	cfg.Order = req.Order
	cfg.Workers = req.Workers
	cfg.Timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	cfg.Retries = req.Retries

	var dialer scanner.Dialer
	if req.Simulate != "" {
		network, ok := simnet.New(req.Simulate)
		if !ok {
			return nil, config.Config{}, fmt.Errorf("unknown simulated target %q", req.Simulate)
		}
		dialer = network
		cfg.Host = "127.0.0.1" // Never contacted; the simulation replaces dialing.
	}
	return scanner.New(dialer, nil), cfg, cfg.Validate()
}

// portUpdate is one finished port, kept small because a scan can send 65,535.
type portUpdate struct {
	Port      int            `json:"port"`
	Status    results.Status `json:"status"`
	LatencyMS float64        `json:"ms"`
	Attempts  int            `json:"attempts"`
	Error     string         `json:"error,omitempty"`
}

type progressMessage struct {
	Type      string       `json:"type"` // "progress"
	Results   []portUpdate `json:"results"`
	Done      int          `json:"done"`
	Total     int          `json:"total"`
	Active    int          `json:"active"`
	Limit     int          `json:"limit"`
	TimeoutMS float64      `json:"timeoutMs"`
	ElapsedMS float64      `json:"elapsedMs"`
}

type doneMessage struct {
	Type       string          `json:"type"` // "done"
	ResolvedIP string          `json:"resolvedIp"`
	StartedAt  time.Time       `json:"startedAt"`
	DurationMS float64         `json:"durationMs"`
	Peak       int             `json:"peak"`
	Summary    results.Summary `json:"summary"`
}

type errorMessage struct {
	Type  string `json:"type"` // "error"
	Error string `json:"error"`
}

// scan runs one scan and streams its results as one JSON message per line. The
// scan stops when the browser closes the request.
func (s *server) scan(w http.ResponseWriter, r *http.Request) {
	var req scanRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorMessage{"error", "invalid request: " + err.Error()})
		return
	}
	scan, cfg, err := req.prepare()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorMessage{"error", err.Error()})
		return
	}

	select {
	case s.slot <- struct{}{}:
		defer func() { <-s.slot }()
	case <-time.After(busyWait):
		writeJSON(w, http.StatusConflict, errorMessage{"error", "another scan is already running"})
		return
	case <-r.Context().Done():
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stream := &liveStream{}
	var report results.Report
	var scanErr error
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		report, scanErr = scan.ScanLive(ctx, cfg, stream.observe)
	}()

	w.Header().Set("Content-Type", "application/x-ndjson")
	encoder := json.NewEncoder(w)
	flusher := http.NewResponseController(w)
	send := func(message any) {
		if encoder.Encode(message) != nil || flusher.Flush() != nil {
			cancel() // The browser is gone.
		}
	}

	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	for running := true; running; {
		select {
		case <-ticker.C:
		case <-finished:
			running = false
		}
		if message, ok := stream.take(); ok {
			send(message)
		}
	}

	if scanErr != nil {
		send(errorMessage{"error", scanErr.Error()})
		return
	}
	send(doneMessage{
		Type:       "done",
		ResolvedIP: report.ResolvedIP,
		StartedAt:  report.StartedAt,
		DurationMS: milliseconds(report.Duration),
		Peak:       report.PeakConcurrency,
		Summary:    report.Summary,
	})
}

// liveStream collects results between two messages to the browser.
type liveStream struct {
	mu      sync.Mutex
	pending []portUpdate
	latest  scanner.Progress
}

// observe implements scanner.Observer. It only stores, so it never slows a scan.
func (l *liveStream) observe(p scanner.Progress) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.latest = p
	l.pending = append(l.pending, portUpdate{
		Port:      p.Result.Port,
		Status:    p.Result.Status,
		LatencyMS: milliseconds(p.Result.Latency),
		Attempts:  p.Result.Attempts,
		Error:     p.Result.Error,
	})
}

// take returns everything collected since the last call, or false if nothing is.
func (l *liveStream) take() (progressMessage, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.pending) == 0 {
		return progressMessage{}, false
	}
	message := progressMessage{
		Type:      "progress",
		Results:   l.pending,
		Done:      l.latest.Done,
		Total:     l.latest.Total,
		Active:    l.latest.Active,
		Limit:     l.latest.Limit,
		TimeoutMS: milliseconds(l.latest.Timeout),
		ElapsedMS: milliseconds(l.latest.Elapsed),
	}
	l.pending = nil
	return message, true
}

func milliseconds(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value) // Fails only if the browser is gone.
}
