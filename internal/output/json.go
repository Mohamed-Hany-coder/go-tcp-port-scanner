package output

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

type jsonConfig struct {
	PortsSpec string  `json:"ports_spec"`
	Workers   int     `json:"workers"`
	Timeout   string  `json:"timeout"`
	TimeoutMS float64 `json:"timeout_ms"`
	Retries   int     `json:"retries"`
	Algorithm string  `json:"algorithm,omitempty"`
	Order     string  `json:"order,omitempty"`
}

type jsonResult struct {
	Port      int            `json:"port"`
	Status    results.Status `json:"status"`
	Latency   string         `json:"latency"`
	LatencyMS float64        `json:"latency_ms"`
	Attempts  int            `json:"attempts"`
	Error     string         `json:"error,omitempty"`
}

type jsonReport struct {
	Target          string          `json:"target"`
	ResolvedIP      string          `json:"resolved_ip,omitempty"`
	Config          jsonConfig      `json:"config"`
	StartedAt       string          `json:"started_at,omitempty"`
	Duration        string          `json:"duration"`
	DurationMS      float64         `json:"duration_ms"`
	PeakConcurrency int             `json:"peak_concurrency"`
	Results         []jsonResult    `json:"results"`
	Summary         results.Summary `json:"summary"`
}

// WriteJSON serializes report as formatted JSON to w.
// Results are sorted in ascending port order without mutating report.Results.
func WriteJSON(w io.Writer, report results.Report) error {
	if w == nil {
		return fmt.Errorf("output writer cannot be nil")
	}

	sorted := slices.Clone(report.Results)
	results.SortResults(sorted)
	summary := results.CalculateSummary(sorted)

	items := make([]jsonResult, 0, len(sorted))
	for _, r := range sorted {
		items = append(items, jsonResult{
			Port:      r.Port,
			Status:    r.Status,
			Latency:   formatLatency(r.Latency),
			LatencyMS: durationMillis(r.Latency),
			Attempts:  r.Attempts,
			Error:     r.Error,
		})
	}

	var startedAt string
	if !report.StartedAt.IsZero() {
		startedAt = report.StartedAt.UTC().Format(time.RFC3339Nano)
	}

	payload := jsonReport{
		Target:     report.Target,
		ResolvedIP: report.ResolvedIP,
		Config: jsonConfig{
			PortsSpec: report.PortsSpec,
			Workers:   report.Workers,
			Timeout:   report.Timeout.String(),
			TimeoutMS: durationMillis(report.Timeout),
			Retries:   report.Retries,
			Algorithm: report.Algorithm,
			Order:     report.Order,
		},
		StartedAt:       startedAt,
		Duration:        formatLatency(report.Duration),
		DurationMS:      durationMillis(report.Duration),
		PeakConcurrency: report.PeakConcurrency,
		Results:         items,
		Summary:         summary,
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}

func durationMillis(d time.Duration) float64 {
	ms := float64(d) / float64(time.Millisecond)
	return math.Round(ms*1000) / 1000
}
