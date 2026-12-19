package config

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const (
	// DefaultTimeout is the default per-port TCP connection timeout.
	DefaultTimeout = time.Second
	// DefaultWorkers is the default number of concurrent worker goroutines.
	DefaultWorkers = 100
	// DefaultRetries is the default number of extra attempts after a timeout.
	DefaultRetries = 1
	// MaxRetries is the largest accepted retry count.
	MaxRetries = 10
	// DefaultAlgorithm is the default scheduling algorithm.
	DefaultAlgorithm = AlgorithmPool
	// DefaultOrder is the default port order.
	DefaultOrder = OrderAscending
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

// Config holds the validated configuration for a TCP port scan. An empty
// Algorithm or Order selects the default.
type Config struct {
	Host      string
	PortsSpec string
	Ports     []int
	Timeout   time.Duration
	Workers   int
	Retries   int
	Algorithm Algorithm
	Order     PortOrder
	Live      bool // show results while scanning
	Format    OutputFormat
}

// DefaultConfig returns a Config populated with default timeout, worker count,
// retry count, algorithm, port order, and output format.
func DefaultConfig() Config {
	return Config{
		Timeout:   DefaultTimeout,
		Workers:   DefaultWorkers,
		Retries:   DefaultRetries,
		Algorithm: DefaultAlgorithm,
		Order:     DefaultOrder,
		Format:    DefaultFormat,
	}
}

// Validate checks that all required fields are present and within valid bounds.
func (c Config) Validate() error {
	if err := validateHost(c.Host); err != nil {
		return err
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
	if c.Retries < 0 || c.Retries > MaxRetries {
		return fmt.Errorf("retries must be between 0 and %d, got %d", MaxRetries, c.Retries)
	}
	if c.Algorithm != "" && !slices.Contains(Algorithms(), c.Algorithm) {
		return fmt.Errorf("unknown algorithm %q: must be one of %s", c.Algorithm, JoinNames(Algorithms()))
	}
	if c.Order != "" && !slices.Contains(PortOrders(), c.Order) {
		return fmt.Errorf("unknown port order %q: must be one of %s", c.Order, JoinNames(PortOrders()))
	}
	if !c.Format.IsValid() {
		return fmt.Errorf("unsupported output format %q: must be %q or %q", c.Format, FormatText, FormatJSON)
	}
	return nil
}

func validateHost(host string) error {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return errors.New("host cannot be empty")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return fmt.Errorf("invalid host %q: whitespace is not allowed", host)
	}
	if _, err := netip.ParseAddr(trimmed); err == nil {
		return nil
	}
	if strings.Contains(trimmed, ":") {
		return fmt.Errorf("invalid IPv6 address or host %q: do not include brackets or port numbers", host)
	}
	if isNumericDotted(trimmed) {
		return fmt.Errorf("invalid IPv4 address %q", host)
	}
	if !isValidHostname(trimmed) {
		return fmt.Errorf("invalid hostname %q", host)
	}
	return nil
}

func isNumericDotted(s string) bool {
	hasDot := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '.' {
			hasDot = true
			continue
		}
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return hasDot
}

func isValidHostname(s string) bool {
	// Allow trailing dot on FQDN (e.g. "localhost."), reject leading dot or >253 chars.
	name := strings.TrimSuffix(s, ".")
	if name == "" || len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			isLower := ch >= 'a' && ch <= 'z'
			isUpper := ch >= 'A' && ch <= 'Z'
			isDigit := ch >= '0' && ch <= '9'
			if !isLower && !isUpper && !isDigit && ch != '-' && ch != '_' {
				return false
			}
		}
	}
	return true
}
