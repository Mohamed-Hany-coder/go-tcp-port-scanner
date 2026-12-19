package web

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
)

// startServer runs the real server on a free port and returns its base URL.
func startServer(t *testing.T) string {
	t.Helper()
	listener, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen returned unexpected error: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, listener) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-served:
			if err != nil {
				t.Errorf("Serve returned unexpected error: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Serve did not stop after its context ended")
		}
	})
	return "http://" + listener.Addr().String()
}

func post(t *testing.T, ctx context.Context, url, body string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/api/scan", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		if name == "Host" {
			req.Host = value
		} else {
			req.Header.Set(name, value)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST failed: %v", err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

const simulatedScan = `{"simulate":"responsive","ports":"1-100","algorithm":"adaptive","order":"ascending","workers":50,"timeoutMs":1000,"retries":1}`

func TestScanStreamsEveryPortThenSummary(t *testing.T) {
	res := post(t, t.Context(), startServer(t), simulatedScan, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}

	seen := map[int]results.Status{}
	var last doneMessage
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		var message struct {
			Type    string
			Results []portUpdate
		}
		if err := json.Unmarshal(lines.Bytes(), &message); err != nil {
			t.Fatalf("invalid line %q: %v", lines.Text(), err)
		}
		for _, result := range message.Results {
			seen[result.Port] = result.Status
		}
		if message.Type == "done" {
			if err := json.Unmarshal(lines.Bytes(), &last); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(seen) != 100 || seen[20] != results.StatusOpen || seen[21] != results.StatusClosed {
		t.Errorf("got %d ports, 20 = %q, 21 = %q", len(seen), seen[20], seen[21])
	}
	if last.Summary.Open != 5 || last.Summary.Total != 100 || last.Peak == 0 {
		t.Errorf("unexpected final message: %+v", last)
	}
}

func TestScanRejectsForeignRequests(t *testing.T) {
	url := startServer(t)
	tests := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"DNS rebinding", map[string]string{"Host": "attacker.example"}, http.StatusForbidden},
		{"another website", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"another origin", map[string]string{"Origin": "https://attacker.example"}, http.StatusForbidden},
		{"another local port", map[string]string{"Origin": "http://127.0.0.1:1"}, http.StatusForbidden},
		{"own page", map[string]string{"Origin": url, "Sec-Fetch-Site": "same-origin"}, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if res := post(t, t.Context(), url, simulatedScan, tc.headers); res.StatusCode != tc.want {
				t.Errorf("status = %d, want %d", res.StatusCode, tc.want)
			}
		})
	}
}

func TestScanRejectsInvalidSettings(t *testing.T) {
	url := startServer(t)
	tests := []struct{ name, old, new, wantError string }{
		{"ports", `"1-100"`, `"0-5"`, "out of range"},
		{"workers", `"workers":50`, `"workers":5000`, "workers must be at most"},
		{"timeout", `"timeoutMs":1000`, `"timeoutMs":0`, "timeout must be between"},
		{"algorithm", `"adaptive"`, `"magic"`, "unknown algorithm"},
		{"scenario", `"responsive"`, `"moon"`, "unknown simulated target"},
		{"no target", `"responsive"`, `""`, "host cannot be empty"},
		{"unknown field", `"retries"`, `"retry"`, "unknown field"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := post(t, t.Context(), url, strings.Replace(simulatedScan, tc.old, tc.new, 1), nil)
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), tc.wantError) {
				t.Errorf("status = %d, body = %s, want 400 mentioning %q", res.StatusCode, body, tc.wantError)
			}
		})
	}
}

// Closing the request must stop the scan, so that the next one can start.
func TestClosingRequestStopsScan(t *testing.T) {
	url := startServer(t)
	slow := strings.NewReplacer("responsive", "firewalled", "adaptive", "sequential").Replace(simulatedScan)

	ctx, cancel := context.WithCancel(t.Context())
	res := post(t, ctx, url, slow, nil) // would take over three minutes
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	cancel()

	start := time.Now()
	if res := post(t, t.Context(), url, simulatedScan, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("next scan: status = %d after %s, want 200", res.StatusCode, time.Since(start))
	}
}

func TestStaticFilesAndOptions(t *testing.T) {
	url := startServer(t)
	for path, want := range map[string]string{
		"/":            "<title>TCP Port Scanner</title>",
		"/app.js":      "runScan",
		"/style.css":   "--open",
		"/api/options": `"adaptive"`,
	} {
		res, err := http.Get(url + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK || !strings.Contains(string(body), want) {
			t.Errorf("GET %s: status = %d, missing %q", path, res.StatusCode, want)
		}
		if res.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s: no Content-Security-Policy", path)
		}
	}
}

func TestListenOnlyAcceptsLocalAddresses(t *testing.T) {
	for _, address := range []string{"0.0.0.0:0", ":0", "192.0.2.1:0", "example.com:0", "nonsense"} {
		if listener, err := Listen(address); err == nil {
			_ = listener.Close()
			t.Errorf("Listen(%q) succeeded, want an error", address)
		}
	}
	var listener net.Listener
	listener, err := Listen("localhost:0")
	if err != nil {
		t.Fatalf("Listen(localhost) returned unexpected error: %v", err)
	}
	_ = listener.Close()
}
