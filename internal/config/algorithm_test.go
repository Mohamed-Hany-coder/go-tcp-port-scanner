package config

import (
	"strings"
	"testing"
)

func TestValidateAlgorithmAndOrder(t *testing.T) {
	base := DefaultConfig()
	base.Host, base.Ports = "127.0.0.1", []int{80}

	for _, algorithm := range append(Algorithms(), "") {
		for _, order := range append(PortOrders(), "") {
			cfg := base
			cfg.Algorithm, cfg.Order = algorithm, order
			if err := cfg.Validate(); err != nil {
				t.Errorf("Validate(%q, %q) = %v, want nil", algorithm, order, err)
			}
		}
	}

	cfg := base
	cfg.Algorithm = "magic"
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "sequential, batch, pool, adaptive") {
		t.Errorf("unknown algorithm: error = %v, want it to list the valid names", err)
	}
	cfg = base
	cfg.Order = "backwards"
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "ascending, random, common") {
		t.Errorf("unknown order: error = %v, want it to list the valid names", err)
	}
	for _, retries := range []int{-1, MaxRetries + 1} {
		cfg = base
		cfg.Retries = retries
		if err := cfg.Validate(); err == nil {
			t.Errorf("Validate accepted %d retries", retries)
		}
	}
}
