package output

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/scanner"
)

func TestLiveWriter(t *testing.T) {
	var buf bytes.Buffer
	live := NewLiveWriter(&buf)
	for done := 1; done <= 100; done++ {
		status := results.StatusClosed
		if done == 5 {
			status = results.StatusOpen
		}
		live.Observe(scanner.Progress{
			Result: results.PortResult{Port: done, Status: status, Latency: time.Millisecond},
			Done:   done, Total: 100, Active: 3, Limit: 4, Timeout: time.Second,
		})
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 11 {
		t.Fatalf("got %d lines, want 1 open port and 10 progress lines:\n%s", len(lines), buf.String())
	}
	if want := "[  5%] port 5 OPEN (1.0ms)"; lines[0] != want {
		t.Errorf("first line = %q, want %q", lines[0], want)
	}
	if want := "[100%] 100/100 ports, 3 running (limit 4), timeout 1000.0ms"; lines[10] != want {
		t.Errorf("last line = %q, want %q", lines[10], want)
	}
}
