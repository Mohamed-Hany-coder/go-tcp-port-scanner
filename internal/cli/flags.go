package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/ports"
)

// ParseFlags parses command-line arguments into a validated config.Config.
// Diagnostic flag usage output is written to stderr.
func ParseFlags(args []string, stderr io.Writer) (config.Config, error) {
	if stderr == nil {
		stderr = io.Discard
	}

	cfg := config.DefaultConfig()
	formatStr := string(cfg.Format)

	fs := flag.NewFlagSet("tcpscan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: tcpscan -host <host> -ports <ports> [options]")
		fmt.Fprintln(stderr, "\nOptions:")
		fs.PrintDefaults()
	}

	fs.StringVar(&cfg.Host, "host", "", "Target IP address or hostname (required)")
	fs.StringVar(&cfg.PortsSpec, "ports", "", "Ports or ranges to scan, e.g. 80, 22,80,443, 1-1024 (required)")
	fs.DurationVar(&cfg.Timeout, "timeout", cfg.Timeout, "TCP connection timeout (e.g. 500ms, 1s)")
	fs.IntVar(&cfg.Workers, "workers", cfg.Workers, "Number of concurrent workers")
	fs.IntVar(&cfg.Retries, "retries", cfg.Retries, "Extra attempts for ports that time out (0-10)")
	fs.StringVar(&formatStr, "format", formatStr, "Output format: text or json")

	if err := fs.Parse(args); err != nil {
		return config.Config{}, err
	}

	if fs.NArg() > 0 {
		return config.Config{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	cfg.Host = strings.TrimSpace(cfg.Host)
	if cfg.Host == "" {
		return config.Config{}, errors.New("target host is required (-host)")
	}

	cfg.PortsSpec = strings.TrimSpace(cfg.PortsSpec)
	if cfg.PortsSpec == "" {
		return config.Config{}, errors.New("ports specification is required (-ports)")
	}

	parsedPorts, err := ports.Parse(cfg.PortsSpec)
	if err != nil {
		return config.Config{}, fmt.Errorf("invalid -ports value: %w", err)
	}
	cfg.Ports = parsedPorts
	cfg.Format = config.OutputFormat(strings.TrimSpace(formatStr))

	if err := cfg.Validate(); err != nil {
		return config.Config{}, err
	}

	return cfg, nil
}
