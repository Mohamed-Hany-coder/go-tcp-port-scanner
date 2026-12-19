package results

import (
	"cmp"
	"slices"
	"time"
)

// Status represents the outcome of probing a single TCP port.
type Status string

const (
	// StatusOpen indicates a TCP connection was established successfully.
	StatusOpen Status = "OPEN"
	// StatusClosed indicates the target explicitly refused the TCP connection.
	StatusClosed Status = "CLOSED"
	// StatusTimeout indicates the connection attempt exceeded the timeout deadline.
	StatusTimeout Status = "TIMEOUT"
	// StatusUnreachable indicates the network reported no route to the target.
	StatusUnreachable Status = "UNREACHABLE"
	// StatusError indicates another network or system error occurred.
	StatusError Status = "ERROR"
	// StatusCanceled indicates the scan stopped before this port had an outcome.
	StatusCanceled Status = "CANCELED"
)

// PortResult stores the probe outcome and measured latency for one TCP port.
// Attempts is zero when the port was never probed.
type PortResult struct {
	Port     int           `json:"port"`
	Status   Status        `json:"status"`
	Latency  time.Duration `json:"latency_ns"`
	Attempts int           `json:"attempts"`
	Error    string        `json:"error,omitempty"`
}

// Summary aggregates counts across all ports in a Report. Total counts only
// ports with an outcome, so it excludes Canceled.
type Summary struct {
	Open        int `json:"open"`
	Closed      int `json:"closed"`
	Timeout     int `json:"timeout"`
	Unreachable int `json:"unreachable"`
	Errors      int `json:"errors"`
	Canceled    int `json:"canceled,omitempty"`
	Total       int `json:"total_scanned"`
}

// Report contains the configuration metadata, individual port results,
// timing data, and aggregated summary for a scan run.
type Report struct {
	Target     string        `json:"target"`
	ResolvedIP string        `json:"resolved_ip,omitempty"`
	PortsSpec  string        `json:"ports_spec"`
	Workers    int           `json:"workers"`
	Timeout    time.Duration `json:"timeout_ns"`
	Retries    int           `json:"retries"`
	Algorithm  string        `json:"algorithm"`
	Order      string        `json:"order"`
	// PeakConcurrency is the highest number of probes that ran at once.
	PeakConcurrency int           `json:"peak_concurrency"`
	StartedAt       time.Time     `json:"started_at"`
	Duration        time.Duration `json:"duration_ns"`
	Results         []PortResult  `json:"results"`
	Summary         Summary       `json:"summary"`
}

// CalculateSummary computes aggregate status counts from a slice of PortResult.
func CalculateSummary(portResults []PortResult) Summary {
	var s Summary
	for _, r := range portResults {
		switch r.Status {
		case StatusOpen:
			s.Open++
		case StatusClosed:
			s.Closed++
		case StatusTimeout:
			s.Timeout++
		case StatusUnreachable:
			s.Unreachable++
		case StatusCanceled:
			s.Canceled++
		default:
			s.Errors++
		}
	}
	s.Total = len(portResults) - s.Canceled
	return s
}

// SortResults sorts portResults in place by ascending port number.
func SortResults(portResults []PortResult) {
	slices.SortFunc(portResults, func(a, b PortResult) int {
		return cmp.Compare(a.Port, b.Port)
	})
}
