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
	// StatusError indicates another network or system error occurred.
	StatusError Status = "ERROR"
	// StatusCanceled indicates the probe was interrupted by context cancellation.
	StatusCanceled Status = "CANCELED"
)

// PortResult stores the probe outcome and measured latency for one TCP port.
type PortResult struct {
	Port    int           `json:"port"`
	Status  Status        `json:"status"`
	Latency time.Duration `json:"latency_ns"`
	Error   string        `json:"error,omitempty"`
}

// Summary aggregates counts across all scanned ports in a Report.
type Summary struct {
	Open     int `json:"open"`
	Closed   int `json:"closed"`
	Timeout  int `json:"timeout"`
	Errors   int `json:"errors"`
	Canceled int `json:"canceled,omitempty"`
	Total    int `json:"total_scanned"`
}

// Report contains the configuration metadata, individual port results,
// timing data, and aggregated summary for a scan run.
type Report struct {
	Target     string        `json:"target"`
	ResolvedIP string        `json:"resolved_ip,omitempty"`
	PortsSpec  string        `json:"ports_spec"`
	Workers    int           `json:"workers"`
	Timeout    time.Duration `json:"timeout_ns"`
	StartedAt  time.Time     `json:"started_at"`
	Duration   time.Duration `json:"duration_ns"`
	Results    []PortResult  `json:"results"`
	Summary    Summary       `json:"summary"`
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
		case StatusCanceled:
			s.Canceled++
		default:
			s.Errors++
		}
	}
	s.Total = len(portResults)
	return s
}

// SortResults sorts portResults in place by ascending port number.
func SortResults(portResults []PortResult) {
	slices.SortFunc(portResults, func(a, b PortResult) int {
		return cmp.Compare(a.Port, b.Port)
	})
}
