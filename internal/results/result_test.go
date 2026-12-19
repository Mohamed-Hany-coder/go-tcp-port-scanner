package results

import (
	"testing"
	"time"
)

func TestCalculateSummary(t *testing.T) {
	input := []PortResult{
		{Port: 22, Status: StatusClosed, Latency: time.Millisecond},
		{Port: 80, Status: StatusOpen, Latency: 2 * time.Millisecond},
		{Port: 443, Status: StatusOpen, Latency: 3 * time.Millisecond},
		{Port: 8080, Status: StatusTimeout, Latency: time.Second, Error: "i/o timeout"},
		{Port: 9000, Status: StatusError, Latency: time.Millisecond, Error: "network unreachable"},
		{Port: 9002, Status: StatusUnreachable, Latency: time.Millisecond, Error: "no route to host"},
		{Port: 9001, Status: StatusCanceled, Latency: time.Millisecond, Error: "context canceled"},
	}

	got := CalculateSummary(input)
	if got.Open != 2 {
		t.Errorf("Open = %d, want 2", got.Open)
	}
	if got.Closed != 1 {
		t.Errorf("Closed = %d, want 1", got.Closed)
	}
	if got.Timeout != 1 {
		t.Errorf("Timeout = %d, want 1", got.Timeout)
	}
	if got.Errors != 1 {
		t.Errorf("Errors = %d, want 1", got.Errors)
	}
	if got.Canceled != 1 {
		t.Errorf("Canceled = %d, want 1", got.Canceled)
	}
	if got.Unreachable != 1 {
		t.Errorf("Unreachable = %d, want 1", got.Unreachable)
	}
	// The canceled port has no outcome, so it does not count as scanned.
	if got.Total != 6 {
		t.Errorf("Total = %d, want 6", got.Total)
	}
}

func TestCalculateSummaryEmpty(t *testing.T) {
	got := CalculateSummary(nil)
	if got != (Summary{}) {
		t.Fatalf("CalculateSummary(nil) = %+v, want zero Summary", got)
	}
}

func TestSortResults(t *testing.T) {
	input := []PortResult{
		{Port: 443, Status: StatusOpen},
		{Port: 22, Status: StatusClosed},
		{Port: 8080, Status: StatusTimeout},
		{Port: 80, Status: StatusOpen},
	}

	SortResults(input)

	wantOrder := []int{22, 80, 443, 8080}
	for i, wantPort := range wantOrder {
		if input[i].Port != wantPort {
			t.Fatalf("after SortResults, index %d has port %d, want %d", i, input[i].Port, wantPort)
		}
	}
}
