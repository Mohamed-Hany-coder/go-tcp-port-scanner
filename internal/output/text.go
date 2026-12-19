package output

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

const (
	bannerLine  = "============================================"
	sectionLine = "--------------------------------------------"
)

// WriteText writes a formatted, human-readable scan report to w.
// Results are sorted in ascending port order without mutating report.Results.
func WriteText(w io.Writer, report results.Report) error {
	if w == nil {
		return fmt.Errorf("output writer cannot be nil")
	}

	sorted := slices.Clone(report.Results)
	results.SortResults(sorted)
	summary := results.CalculateSummary(sorted)

	var b strings.Builder

	b.WriteString(bannerLine + "\n\n")
	b.WriteString("              GO TCP PORT SCANNER\n\n")
	b.WriteString(bannerLine + "\n\n")

	fmt.Fprintf(&b, "Target: %s\n", report.Target)
	if report.ResolvedIP != "" && report.ResolvedIP != report.Target {
		fmt.Fprintf(&b, "Resolved IP: %s\n", report.ResolvedIP)
	}
	fmt.Fprintf(&b, "Ports: %s\n", report.PortsSpec)
	if report.Algorithm != "" {
		fmt.Fprintf(&b, "Algorithm: %s (port order: %s)\n", report.Algorithm, report.Order)
	}
	fmt.Fprintf(&b, "Workers: %d (peak used: %d)\n", report.Workers, report.PeakConcurrency)
	fmt.Fprintf(&b, "Timeout: %s\n", report.Timeout)
	fmt.Fprintf(&b, "Retries: %d\n", report.Retries)
	if report.Duration > 0 {
		fmt.Fprintf(&b, "Duration: %s\n", formatLatency(report.Duration))
	}
	b.WriteByte('\n')

	b.WriteString(sectionLine + "\n")
	fmt.Fprintf(&b, "%-10s %-15s %s\n", "PORT", "STATUS", "LATENCY")
	b.WriteString(sectionLine + "\n")

	if summary.Total == 0 {
		b.WriteString("(no ports scanned)\n")
	} else {
		for _, r := range sorted {
			if r.Status == results.StatusCanceled {
				continue // Counted in the summary; there is no outcome to show.
			}
			if r.Error != "" {
				fmt.Fprintf(&b, "%-10d %-15s %-12s (%s)\n", r.Port, r.Status, formatLatency(r.Latency), r.Error)
			} else {
				fmt.Fprintf(&b, "%-10d %-15s %s\n", r.Port, r.Status, formatLatency(r.Latency))
			}
		}
	}

	b.WriteString(sectionLine + "\n\n")
	b.WriteString("SCAN SUMMARY\n\n")
	fmt.Fprintf(&b, "%-18s%d\n", "Open:", summary.Open)
	fmt.Fprintf(&b, "%-18s%d\n", "Closed:", summary.Closed)
	fmt.Fprintf(&b, "%-18s%d\n", "Timeout:", summary.Timeout)
	fmt.Fprintf(&b, "%-18s%d\n", "Unreachable:", summary.Unreachable)
	fmt.Fprintf(&b, "%-18s%d\n", "Errors:", summary.Errors)
	if summary.Canceled > 0 {
		fmt.Fprintf(&b, "%-18s%d\n", "Canceled:", summary.Canceled)
	}
	fmt.Fprintf(&b, "%-18s%d\n\n", "Total scanned:", summary.Total)

	b.WriteString(bannerLine + "\n\n")
	if summary.Canceled > 0 {
		b.WriteString("Scan canceled before completion.\n")
	} else {
		b.WriteString("Scan completed.\n")
	}

	_, err := io.WriteString(w, b.String())
	return err
}

func formatLatency(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	return fmt.Sprintf("%.1fms", ms)
}
