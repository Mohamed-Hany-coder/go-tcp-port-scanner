package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

func sampleReport() results.Report {
	return results.Report{
		Target:     "localhost",
		ResolvedIP: "127.0.0.1",
		PortsSpec:  "22,80,443,8080,9000",
		Workers:    100,
		Timeout:    time.Second,
		StartedAt:  time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC),
		Duration:   15500 * time.Microsecond,
		// Intentionally unsorted to verify output formatters sort deterministically.
		Results: []results.PortResult{
			{Port: 443, Status: results.StatusOpen, Latency: 1100 * time.Microsecond},
			{Port: 22, Status: results.StatusClosed, Latency: 1200 * time.Microsecond},
			{Port: 9000, Status: results.StatusError, Latency: 400 * time.Microsecond, Error: "network unreachable"},
			{Port: 8080, Status: results.StatusTimeout, Latency: time.Second, Error: "i/o timeout"},
			{Port: 80, Status: results.StatusOpen, Latency: 800 * time.Microsecond},
		},
	}
}

func TestWriteTextFormattingAndSorting(t *testing.T) {
	report := sampleReport()
	var buf bytes.Buffer

	if err := WriteText(&buf, report); err != nil {
		t.Fatalf("WriteText returned unexpected error: %v", err)
	}

	out := buf.String()
	expectedSubstrings := []string{
		"GO TCP PORT SCANNER",
		"Target: localhost",
		"Resolved IP: 127.0.0.1",
		"Ports: 22,80,443,8080,9000",
		"Workers: 100",
		"Timeout: 1s",
		"PORT",
		"STATUS",
		"LATENCY",
		"22         CLOSED          1.2ms",
		"80         OPEN            0.8ms",
		"443        OPEN            1.1ms",
		"8080       TIMEOUT         1000.0ms     (i/o timeout)",
		"9000       ERROR           0.4ms        (network unreachable)",
		"SCAN SUMMARY",
		"Open:             2",
		"Closed:           1",
		"Timeout:          1",
		"Errors:           1",
		"Total scanned:    5",
		"Scan completed.",
	}
	for _, sub := range expectedSubstrings {
		if !strings.Contains(out, sub) {
			t.Errorf("text output missing %q\nFull output:\n%s", sub, out)
		}
	}

	// Verify ascending sort order in rendered lines.
	idx22 := strings.Index(out, "\n22 ")
	idx80 := strings.Index(out, "\n80 ")
	idx443 := strings.Index(out, "\n443 ")
	idx8080 := strings.Index(out, "\n8080 ")
	idx9000 := strings.Index(out, "\n9000 ")
	if !(idx22 < idx80 && idx80 < idx443 && idx443 < idx8080 && idx8080 < idx9000) {
		t.Fatalf("ports are not sorted in text output:\n%s", out)
	}

	// Verify caller slice was not mutated.
	if report.Results[0].Port != 443 {
		t.Fatalf("WriteText mutated caller's Results slice")
	}
}

func TestWriteTextEmptyAndCanceled(t *testing.T) {
	t.Run("empty results", func(t *testing.T) {
		var buf bytes.Buffer
		report := results.Report{
			Target:    "127.0.0.1",
			PortsSpec: "80",
			Workers:   10,
			Timeout:   time.Second,
		}
		if err := WriteText(&buf, report); err != nil {
			t.Fatalf("WriteText returned unexpected error: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, "(no ports scanned)") {
			t.Errorf("expected empty placeholder in output:\n%s", out)
		}
		if !strings.Contains(out, "Total scanned:    0") {
			t.Errorf("expected Total scanned: 0 in output:\n%s", out)
		}
	})

	t.Run("canceled results", func(t *testing.T) {
		var buf bytes.Buffer
		report := results.Report{
			Target:    "127.0.0.1",
			PortsSpec: "80",
			Workers:   10,
			Timeout:   time.Second,
			Results: []results.PortResult{
				{Port: 80, Status: results.StatusCanceled, Error: "context canceled"},
			},
		}
		if err := WriteText(&buf, report); err != nil {
			t.Fatalf("WriteText returned unexpected error: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, "Canceled:         1") {
			t.Errorf("expected Canceled count in output:\n%s", out)
		}
		if !strings.Contains(out, "Scan canceled before completion.") {
			t.Errorf("expected canceled status footer in output:\n%s", out)
		}
	})
}

func TestWriteJSONValidStructureAndSorting(t *testing.T) {
	report := sampleReport()
	var buf bytes.Buffer

	if err := WriteJSON(&buf, report); err != nil {
		t.Fatalf("WriteJSON returned unexpected error: %v", err)
	}

	if !json.Valid(buf.Bytes()) {
		t.Fatalf("output is not valid JSON:\n%s", buf.String())
	}

	var decoded struct {
		Target     string `json:"target"`
		ResolvedIP string `json:"resolved_ip"`
		Config     struct {
			PortsSpec string  `json:"ports_spec"`
			Workers   int     `json:"workers"`
			Timeout   string  `json:"timeout"`
			TimeoutMS float64 `json:"timeout_ms"`
		} `json:"config"`
		StartedAt  string  `json:"started_at"`
		Duration   string  `json:"duration"`
		DurationMS float64 `json:"duration_ms"`
		Results    []struct {
			Port      int            `json:"port"`
			Status    results.Status `json:"status"`
			Latency   string         `json:"latency"`
			LatencyMS float64        `json:"latency_ms"`
			Error     string         `json:"error"`
		} `json:"results"`
		Summary results.Summary `json:"summary"`
	}

	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("failed to unmarshal JSON output: %v", err)
	}

	if decoded.Target != "localhost" || decoded.ResolvedIP != "127.0.0.1" {
		t.Errorf("unexpected target metadata: target=%q ip=%q", decoded.Target, decoded.ResolvedIP)
	}
	if decoded.Config.Workers != 100 || decoded.Config.Timeout != "1s" || decoded.Config.TimeoutMS != 1000 {
		t.Errorf("unexpected config block: %+v", decoded.Config)
	}
	if decoded.DurationMS != 15.5 {
		t.Errorf("DurationMS = %v, want 15.5", decoded.DurationMS)
	}
	if len(decoded.Results) != 5 {
		t.Fatalf("len(Results) = %d, want 5", len(decoded.Results))
	}

	wantPorts := []int{22, 80, 443, 8080, 9000}
	for i, wantPort := range wantPorts {
		if decoded.Results[i].Port != wantPort {
			t.Fatalf("Results[%d].Port = %d, want %d", i, decoded.Results[i].Port, wantPort)
		}
	}
	if decoded.Results[4].Error != "network unreachable" {
		t.Errorf("expected error text on port 9000, got %q", decoded.Results[4].Error)
	}
	if decoded.Results[1].Error != "" {
		t.Errorf("expected empty error on OPEN port 80, got %q", decoded.Results[1].Error)
	}
	if decoded.Summary.Open != 2 || decoded.Summary.Closed != 1 || decoded.Summary.Timeout != 1 || decoded.Summary.Errors != 1 || decoded.Summary.Total != 5 {
		t.Errorf("unexpected JSON summary: %+v", decoded.Summary)
	}
}

func TestWriteJSONEmptyResultsSerializesArray(t *testing.T) {
	var buf bytes.Buffer
	report := results.Report{
		Target:    "127.0.0.1",
		PortsSpec: "80",
		Workers:   10,
		Timeout:   time.Second,
	}

	if err := WriteJSON(&buf, report); err != nil {
		t.Fatalf("WriteJSON returned unexpected error: %v", err)
	}

	if !strings.Contains(buf.String(), `"results": []`) {
		t.Fatalf("expected empty JSON array for results, got:\n%s", buf.String())
	}
}

func TestWriteNilWriterReturnsError(t *testing.T) {
	if err := WriteText(nil, results.Report{}); err == nil {
		t.Fatal("expected error when WriteText receives nil writer")
	}
	if err := WriteJSON(nil, results.Report{}); err == nil {
		t.Fatal("expected error when WriteJSON receives nil writer")
	}
}
