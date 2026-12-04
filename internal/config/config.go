package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// DefaultTimeout is the default per-port TCP connection timeout.
	DefaultTimeout = time.Second
	// DefaultWorkers is the default number of concurrent worker goroutines.
	DefaultWorkers = 100
	// DefaultFormat is the default output format.
	DefaultFormat = FormatText

	minPort = 1
	maxPort = 65535
)

// OutputFormat identifies the supported scan report formats.
type OutputFormat string

const (
	// FormatText formats results as a human-readable terminal report.
	FormatText OutputFormat = "text"
	// FormatJSON formats results as structured JSON.
	FormatJSON OutputFormat = "json"
)

// IsValid reports whether f is a supported output format.
func (f OutputFormat) IsValid() bool {
	return f == FormatText || f == FormatJSON
}

// Config holds the validated configuration for a TCP port scan.
type Config struct {
	Host      string
	PortsSpec string
	Ports     []int
	Timeout   time.Duration
	Workers   int
	Format    OutputFormat
}

// DefaultConfig returns a Config populated with default timeout, worker count,
// and output format.
func DefaultConfig() Config {
	return Config{
		Timeout: DefaultTimeout,
		Workers: DefaultWorkers,
		Format:  DefaultFormat,
	}
}

// Validate checks that all required fields are present and within valid bounds.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Host) == "" {
		return errors.New("host cannot be empty")
	}
	if len(c.Ports) == 0 {
		return errors.New("at least one target port must be specified")
	}
	for _, port := range c.Ports {
		if port < minPort || port > maxPort {
			return fmt.Errorf("port %d out of range: must be between %d and %d", port, minPort, maxPort)
		}
	}
	if c.Timeout <= 0 {
		return fmt.Errorf("timeout must be greater than zero, got %s", c.Timeout)
	}
	if c.Workers <= 0 {
		return fmt.Errorf("workers must be greater than zero, got %d", c.Workers)
	}
	if !c.Format.IsValid() {
		return fmt.Errorf("unsupported output format %q: must be %q or %q", c.Format, FormatText, FormatJSON)
	}
	return nil
}
