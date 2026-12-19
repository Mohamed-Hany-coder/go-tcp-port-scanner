package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func startLocalListener(t *testing.T) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind local listener: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	return port, func() {
		_ = ln.Close()
		<-done
	}
}

func reserveClosedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestIntegrationSingleOpenAndClosedTextOutput(t *testing.T) {
	openPort, stop := startLocalListener(t)
	defer stop()
	closedPort := reserveClosedPort(t)

	var stdout, stderr bytes.Buffer
	spec := fmt.Sprintf("%d,%d", openPort, closedPort)
	code := run(context.Background(), []string{
		"-host", "127.0.0.1",
		"-ports", spec,
		"-timeout", "500ms",
		"-workers", "4",
		"-format", "text",
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("unexpected stderr output: %s", stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, fmt.Sprintf("%d", openPort)) || !strings.Contains(out, "OPEN") {
		t.Errorf("expected open port %d in text output:\n%s", openPort, out)
	}
	if !strings.Contains(out, fmt.Sprintf("%d", closedPort)) || !strings.Contains(out, "CLOSED") {
		t.Errorf("expected closed port %d in text output:\n%s", closedPort, out)
	}
	if !strings.Contains(out, "Open:             1") || !strings.Contains(out, "Closed:           1") {
		t.Errorf("expected 1 open and 1 closed in summary:\n%s", out)
	}
}

func TestIntegrationMixedPortsAndJSONOutput(t *testing.T) {
	openPort, stop := startLocalListener(t)
	defer stop()
	closedPort := reserveClosedPort(t)

	// Mixed specification with single ports, duplicate, and range.
	rangeStart := closedPort
	rangeEnd := closedPort
	if closedPort < 65535 {
		rangeEnd = closedPort + 1
	}
	spec := fmt.Sprintf("%d,%d,%d-%d", openPort, openPort, rangeStart, rangeEnd)

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{
		"-host", "127.0.0.1",
		"-ports", spec,
		"-timeout", "500ms",
		"-workers", "2",
		"-format", "json",
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%s)", code, stderr.String())
	}

	var decoded struct {
		Target string `json:"target"`
		Config struct {
			PortsSpec string `json:"ports_spec"`
			Workers   int    `json:"workers"`
			Timeout   string `json:"timeout"`
		} `json:"config"`
		Results []struct {
			Port   int    `json:"port"`
			Status string `json:"status"`
		} `json:"results"`
		Summary struct {
			Open  int `json:"open"`
			Total int `json:"total_scanned"`
		} `json:"summary"`
	}

	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout.String())
	}

	if decoded.Target != "127.0.0.1" {
		t.Errorf("target = %q, want 127.0.0.1", decoded.Target)
	}
	if decoded.Config.Workers != 2 || decoded.Config.Timeout != "500ms" {
		t.Errorf("unexpected config in JSON: %+v", decoded.Config)
	}
	if decoded.Summary.Open < 1 {
		t.Errorf("expected at least 1 open port, got %d", decoded.Summary.Open)
	}
	if decoded.Summary.Total != len(decoded.Results) || decoded.Summary.Total < 2 {
		t.Errorf("unexpected total scanned: summary=%d results=%d", decoded.Summary.Total, len(decoded.Results))
	}

	for i := 1; i < len(decoded.Results); i++ {
		if decoded.Results[i-1].Port >= decoded.Results[i].Port {
			t.Fatalf("JSON results not strictly sorted: %+v", decoded.Results)
		}
	}
}

func TestIntegrationCLIErrorCases(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{
			name:     "help flag exits zero",
			args:     []string{"-h"},
			wantCode: 0,
		},
		{
			name:     "invalid IP address",
			args:     []string{"-host", "999.999.999.999", "-ports", "80"},
			wantCode: 1,
		},
		{
			name:     "invalid port range",
			args:     []string{"-host", "127.0.0.1", "-ports", "100-50"},
			wantCode: 1,
		},
		{
			name:     "invalid timeout",
			args:     []string{"-host", "127.0.0.1", "-ports", "80", "-timeout", "0s"},
			wantCode: 1,
		},
		{
			name:     "invalid worker count",
			args:     []string{"-host", "127.0.0.1", "-ports", "80", "-workers", "0"},
			wantCode: 1,
		},
		{
			name:     "invalid retries",
			args:     []string{"-host", "127.0.0.1", "-ports", "80", "-retries", "-1"},
			wantCode: 1,
		},
		{
			name:     "unknown algorithm",
			args:     []string{"-host", "127.0.0.1", "-ports", "80", "-algorithm", "magic"},
			wantCode: 1,
		},
		{
			name:     "unknown port order",
			args:     []string{"-host", "127.0.0.1", "-ports", "80", "-order", "backwards"},
			wantCode: 1,
		},
		{
			name:     "invalid format",
			args:     []string{"-host", "127.0.0.1", "-ports", "80", "-format", "yaml"},
			wantCode: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), tc.args, &stdout, &stderr)
			if code != tc.wantCode {
				t.Fatalf("run(%v) exit code = %d, want %d (stderr=%s)", tc.args, code, tc.wantCode, stderr.String())
			}
		})
	}
}

func TestIntegrationAdaptiveWithLiveOutput(t *testing.T) {
	openPort, stop := startLocalListener(t)
	defer stop()

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{
		"-host", "127.0.0.1", "-ports", fmt.Sprint(openPort),
		"-algorithm", "adaptive", "-order", "random", "-live", "-format", "json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if want := fmt.Sprintf("port %d OPEN", openPort); !strings.Contains(stderr.String(), want) {
		t.Errorf("live output missing %q:\n%s", want, stderr.String())
	}
	// Live output goes to stderr, so stdout must stay valid JSON.
	if !json.Valid(stdout.Bytes()) || !strings.Contains(stdout.String(), `"algorithm": "adaptive"`) {
		t.Errorf("unexpected JSON output:\n%s", stdout.String())
	}
}

func TestIntegrationCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var stdout, stderr bytes.Buffer
	code := run(ctx, []string{
		"-host", "127.0.0.1",
		"-ports", "80",
		"-timeout", time.Second.String(),
		"-workers", "1",
		"-format", "text",
	}, &stdout, &stderr)

	if code != 130 {
		t.Fatalf("exit code = %d, want 130 on canceled context (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "interrupted") {
		t.Errorf("expected interruption notice on stderr, got: %s", stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, "Scan canceled before completion.") || strings.Contains(out, "Scan completed.") {
		t.Errorf("expected report to say the scan was canceled, got:\n%s", out)
	}
}
