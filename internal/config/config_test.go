package config

import (
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Timeout != time.Second {
		t.Fatalf("DefaultConfig().Timeout = %s, want 1s", cfg.Timeout)
	}
	if cfg.Workers != 100 {
		t.Fatalf("DefaultConfig().Workers = %d, want 100", cfg.Workers)
	}
	if cfg.Format != FormatText {
		t.Fatalf("DefaultConfig().Format = %q, want %q", cfg.Format, FormatText)
	}
}

func TestConfigValidateValid(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "text format with defaults",
			cfg: Config{
				Host:      "127.0.0.1",
				PortsSpec: "80,443",
				Ports:     []int{80, 443},
				Timeout:   DefaultTimeout,
				Workers:   DefaultWorkers,
				Format:    FormatText,
			},
		},
		{
			name: "json format with custom settings",
			cfg: Config{
				Host:      "localhost",
				PortsSpec: "1-10",
				Ports:     []int{1, 2, 10},
				Timeout:   250 * time.Millisecond,
				Workers:   10,
				Format:    FormatJSON,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); err != nil {
				t.Fatalf("Validate() returned unexpected error: %v", err)
			}
		})
	}
}

func TestConfigValidateInvalid(t *testing.T) {
	validBase := func() Config {
		return Config{
			Host:      "127.0.0.1",
			PortsSpec: "80",
			Ports:     []int{80},
			Timeout:   time.Second,
			Workers:   100,
			Format:    FormatText,
		}
	}

	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name:   "empty host",
			mutate: func(c *Config) { c.Host = "" },
		},
		{
			name:   "whitespace host",
			mutate: func(c *Config) { c.Host = "   " },
		},
		{
			name:   "empty ports slice",
			mutate: func(c *Config) { c.Ports = nil },
		},
		{
			name:   "port below minimum",
			mutate: func(c *Config) { c.Ports = []int{0} },
		},
		{
			name:   "port above maximum",
			mutate: func(c *Config) { c.Ports = []int{65536} },
		},
		{
			name:   "zero timeout",
			mutate: func(c *Config) { c.Timeout = 0 },
		},
		{
			name:   "negative timeout",
			mutate: func(c *Config) { c.Timeout = -500 * time.Millisecond },
		},
		{
			name:   "zero workers",
			mutate: func(c *Config) { c.Workers = 0 },
		},
		{
			name:   "negative workers",
			mutate: func(c *Config) { c.Workers = -10 },
		},
		{
			name:   "empty format",
			mutate: func(c *Config) { c.Format = "" },
		},
		{
			name:   "unsupported format",
			mutate: func(c *Config) { c.Format = "xml" },
		},
		{
			name:   "uppercase format",
			mutate: func(c *Config) { c.Format = "TEXT" },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validBase()
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("Validate() succeeded for invalid config %+v, expected error", cfg)
			}
		})
	}
}
