package cli

import (
	"bytes"
	"errors"
	"flag"
	"slices"
	"testing"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
)

func TestParseFlagsValid(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantHost    string
		wantPorts   []int
		wantTimeout time.Duration
		wantWorkers int
		wantFormat  config.OutputFormat
	}{
		{
			name:        "required flags with defaults",
			args:        []string{"-host", "127.0.0.1", "-ports", "80"},
			wantHost:    "127.0.0.1",
			wantPorts:   []int{80},
			wantTimeout: time.Second,
			wantWorkers: 100,
			wantFormat:  config.FormatText,
		},
		{
			name:        "all flags customized with mixed ports",
			args:        []string{"-host", " localhost ", "-ports", "443,22,80,8000-8002", "-timeout", "500ms", "-workers", "50", "-format", "json"},
			wantHost:    "localhost",
			wantPorts:   []int{22, 80, 443, 8000, 8001, 8002},
			wantTimeout: 500 * time.Millisecond,
			wantWorkers: 50,
			wantFormat:  config.FormatJSON,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			cfg, err := ParseFlags(tc.args, &stderr)
			if err != nil {
				t.Fatalf("ParseFlags(%v) returned unexpected error: %v", tc.args, err)
			}
			if cfg.Host != tc.wantHost {
				t.Errorf("Host = %q, want %q", cfg.Host, tc.wantHost)
			}
			if !slices.Equal(cfg.Ports, tc.wantPorts) {
				t.Errorf("Ports = %v, want %v", cfg.Ports, tc.wantPorts)
			}
			if cfg.Timeout != tc.wantTimeout {
				t.Errorf("Timeout = %s, want %s", cfg.Timeout, tc.wantTimeout)
			}
			if cfg.Workers != tc.wantWorkers {
				t.Errorf("Workers = %d, want %d", cfg.Workers, tc.wantWorkers)
			}
			if cfg.Format != tc.wantFormat {
				t.Errorf("Format = %q, want %q", cfg.Format, tc.wantFormat)
			}
		})
	}
}

func TestParseFlagsInvalid(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{
			name: "no arguments",
			args: nil,
		},
		{
			name: "missing host",
			args: []string{"-ports", "80"},
		},
		{
			name: "whitespace host",
			args: []string{"-host", "   ", "-ports", "80"},
		},
		{
			name: "missing ports",
			args: []string{"-host", "127.0.0.1"},
		},
		{
			name: "empty ports",
			args: []string{"-host", "127.0.0.1", "-ports", "   "},
		},
		{
			name: "invalid port range",
			args: []string{"-host", "127.0.0.1", "-ports", "100-50"},
		},
		{
			name: "zero timeout",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-timeout", "0s"},
		},
		{
			name: "negative timeout",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-timeout", "-1s"},
		},
		{
			name: "malformed timeout",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-timeout", "fast"},
		},
		{
			name: "zero workers",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-workers", "0"},
		},
		{
			name: "negative workers",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-workers", "-5"},
		},
		{
			name: "non-numeric workers",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-workers", "many"},
		},
		{
			name: "unsupported format",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-format", "csv"},
		},
		{
			name: "unknown flag",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "-unknown", "1"},
		},
		{
			name: "unexpected positional argument",
			args: []string{"-host", "127.0.0.1", "-ports", "80", "extra"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			cfg, err := ParseFlags(tc.args, &stderr)
			if err == nil {
				t.Fatalf("ParseFlags(%v) succeeded with %+v, expected error", tc.args, cfg)
			}
		})
	}
}

func TestParseFlagsHelp(t *testing.T) {
	var stderr bytes.Buffer
	_, err := ParseFlags([]string{"-h"}, &stderr)
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("ParseFlags([-h]) error = %v, want flag.ErrHelp", err)
	}
	if stderr.Len() == 0 {
		t.Fatal("expected usage output on stderr for -h")
	}
}
