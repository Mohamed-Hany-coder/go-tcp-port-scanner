# Go TCP Port Scanner (`tcpscan`)

A modular, concurrent TCP Connect port scanner written in Go using only the Go standard library. It probes IPv4, IPv6, and DNS hostname targets across configurable port specifications, classifies each port outcome accurately, measures connection latency, and outputs sorted text or JSON reports.

---

## Project Objectives

- Demonstrate clean, idiomatic Go architecture with strict separation between CLI parsing, configuration validation, port parsing, network probing, and output presentation.
- Implement a bounded worker pool using goroutines, channels, `sync.WaitGroup`, and `context.Context` without goroutine leaks or race conditions.
- Perform accurate TCP Connect (`connect()`) classification (`OPEN`, `CLOSED`, `TIMEOUT`, `UNREACHABLE`, `ERROR`, `CANCELED`) rather than treating all failed dials as closed.

---

## Main Features

- **Flexible Target Input:** Supports IPv4 addresses, IPv6 addresses, and DNS hostnames (with upfront single-shot DNS resolution).
- **Rich Port Specifications:** Parses single ports, comma-separated lists, inclusive ranges, and mixed combinations with deduplication and ascending sorting.
- **Four Scheduling Algorithms:** `sequential`, `batch`, `pool`, and `adaptive` (`-algorithm`), with three port orders (`-order`).
- **Graphical Interface:** A local web page with a live port map, results table, export, and an algorithm comparison. Built into the same program.
- **Live Results:** `-live` shows open ports and progress while the scan runs.
- **Bounded Concurrency:** Configurable worker pool size (`-workers`) prevents unbounded goroutine creation.
- **Context-Aware Timeouts & Signals:** Per-attempt timeouts via `net.Dialer.DialContext` and graceful `SIGINT`/`SIGTERM` cancellation.
- **Accurate Outcome Classification:** Distinguishes `OPEN`, `CLOSED` (explicit `ECONNREFUSED`/`WSAECONNREFUSED`), `TIMEOUT`, `UNREACHABLE` (no route to the target), `ERROR`, and `CANCELED` (not scanned because the scan stopped).
- **Automatic Retries:** Ports that time out are tried again (`-retries`), so one lost packet does not hide an open port.
- **Dual Output Formats:** Aligned terminal report (`text`) and machine-readable `json` output with latency metrics and summary statistics.
- **Zero External Dependencies:** Built exclusively on the Go standard library. The interface uses plain HTML, CSS, and JavaScript.

---

## Graphical Interface

Double-click the program, or run it without arguments:

```bash
go run ./cmd/tcpscan
```

The interface opens in your browser at `http://127.0.0.1:8765`. Press Ctrl+C in the terminal to stop it.

- **Scan** shows every port as a square that is colored in as results arrive, plus a chart of how many ports are checked at once, a searchable results table, and CSV and JSON export.
- **Compare algorithms** runs the chosen algorithms one after another on the same target and charts their time and the open ports each one found.
- **Simulated targets** (firewalled, overloaded, partly filtered, responsive) show the differences between algorithms without sending any network traffic.

Options: `tcpscan gui -addr 127.0.0.1:9000` selects another port, and `-no-browser` does not open the browser.

The server accepts connections only from this computer. It also rejects requests from other websites (cross-origin requests and DNS rebinding), so a web page you visit cannot start scans.

---

## Scheduling Algorithms

| Algorithm | How it works | Strength | Weakness |
|---|---|---|---|
| `sequential` | One port at a time | Simplest, gentlest on the target | Very slow |
| `batch` | Starts `-workers` probes, waits for all, repeats | Simple and bounded | One slow port holds up its whole batch |
| `pool` (default) | `-workers` goroutines share one queue | No waiting between ports | Fixed speed and timeout, whatever the network does |
| `adaptive` | Adjusts speed and timeout from measurements | Fast on firewalled hosts, backs off on overloaded ones | Short warm-up; more complex |

`adaptive` reuses two algorithms from TCP itself:

- **AIMD congestion control** sets how many probes run at once, up to `-workers`. It starts at 10 and grows quickly, then by about one per round. It halves when a port answers only after a retry, which proves a packet was lost. A port that never answers does *not* slow it down, because that usually means a firewall. At the end, a sample of up to 10 ports that timed out is checked again gently; if that (or an earlier retry) proves packets were lost, all of them are checked again.
- **Jacobson/Karels timeout** replaces the fixed timeout with `SRTT + 4 x RTTVAR`, calculated from measured response times (at least 100ms, at most `-timeout`, doubled on a retry). Until the first port answers it uses `-timeout`, so a host that never answers is not scanned any faster.

Port orders: `ascending` (default), `random` (Fisher-Yates shuffle), and `common` (well-known service ports first).

### Comparison

1,000 ports (50 open), 100 workers, 1s timeout, 1 retry, 20ms response time, on a **simulated** network with a virtual clock. Real networks will differ. The last row is the average of 1,920 runs, because which packets are lost varies.

| Scenario | `sequential` | `batch` | `pool` | `adaptive` |
|---|---|---|---|---|
| Every port answers | 20.0s | 0.20s | **0.20s** | 0.26s |
| 1 in 10 ports filtered | 218s | 20.0s | 3.0s | **1.5s** |
| All but the open ports filtered | 1901s | 20.0s | 20.0s | **6.5s** |
| Host drops packets above 30 at once | 20.0s, all 50 found | 20.0s, 32.9 found | 2.0s, 47.7 found | **0.9s, all 50 found** |

Reproduce it, or benchmark against the local machine:

```bash
go test -v -run TestAlgorithmComparison ./internal/scanner
go test -run "^$" -bench Algorithms ./internal/scanner
```

---

## Technology Stack

- **Language:** Go `1.27.4`
- **Standard Library:** `net`, `net/http`, `net/netip`, `embed`, `context`, `sync`, `flag`, `encoding/json`, `time`, `os/signal`, `syscall`, `testing`
- **CI / Automation:** GitHub Actions, `gofmt`, `go vet`, Go race detector (`-race`), `Makefile`

---

## Architecture Explanation

The codebase follows an acyclic package structure where networking logic never depends on CLI flags or formatting:

1. **`cmd/tcpscan`** (`main.go`): Thin entrypoint wiring `signal.NotifyContext`, CLI flag parsing, scanner execution, and report formatting.
2. **`internal/cli`** (`flags.go`): Parses CLI flags with an isolated `flag.FlagSet` and rejects unexpected positional arguments.
3. **`internal/config`** (`config.go`): Holds `Config`, default values, and validation rules for host/IP syntax, port bounds, timeout, workers, and output format.
4. **`internal/ports`** (`parse.go`, `order.go`): Parses port expressions into a deduplicated, ascending slice of valid ports (`1–65535`).
5. **`internal/results`** (`result.go`): Defines `Status`, `PortResult`, `Summary`, `Report`, `CalculateSummary`, and `SortResults`.
6. **`internal/scanner`** (`scanner.go`, `probe.go`, `errno_*.go`): Resolves hostnames once, schedules probes with the selected algorithm (`strategy.go`, `adaptive.go`), probes each port with `DialContext`, closes open connections immediately, classifies errors cross-platform, and collects results over `resultsCh`, passing each one to an optional live observer.
7. **`internal/output`** (`text.go`, `json.go`, `live.go`): Renders sorted reports and summary counts to any `io.Writer`.

8. **`internal/web`** (`server.go`, `static/`): Serves the graphical interface and streams live results to it, one JSON message per line.
9. **`internal/simnet`** (`simnet.go`): Simulates targets for tests and for the interface's simulated scans.

### Architecture Diagram

```mermaid
flowchart TD
    User["User CLI"] --> Main["cmd/tcpscan (main.go)"]
    Main --> CLI["internal/cli (ParseFlags)"]
    Main --> Web["internal/web (Graphical interface)"]
    Browser["Browser"] <--> Web
    Web --> Scanner
    CLI --> Ports["internal/ports (Parse)"]
    CLI --> Config["internal/config (Validate)"]
    Main --> Scanner["internal/scanner (Worker Pool)"]
    Config --> Scanner
    Scanner --> Probe["internal/scanner (Prober / DialContext)"]
    Probe --> Results["internal/results (Report & Summary)"]
    Main --> Output["internal/output (Text & JSON)"]
    Results --> Output
    Output --> Stdout["stdout / io.Writer"]
```

---

## Project Directory Structure

```text
go-tcp-port-scanner/
├── .github/
│   └── workflows/
│       └── ci.yml
├── cmd/
│   └── tcpscan/
│       ├── gui.go
│       ├── gui_test.go
│       ├── main.go
│       └── main_test.go
├── internal/
│   ├── cli/
│   │   ├── doc.go
│   │   ├── flags.go
│   │   ├── flags_test.go
│   │   └── gui.go
│   ├── config/
│   │   ├── doc.go
│   │   ├── algorithm.go
│   │   ├── algorithm_test.go
│   │   ├── config.go
│   │   └── config_test.go
│   ├── output/
│   │   ├── doc.go
│   │   ├── json.go
│   │   ├── live.go
│   │   ├── live_test.go
│   │   ├── output_test.go
│   │   └── text.go
│   ├── ports/
│   │   ├── doc.go
│   │   ├── order.go
│   │   ├── order_test.go
│   │   ├── parse.go
│   │   ├── parse_test.go
│   │   └── services.go
│   ├── results/
│   │   ├── doc.go
│   │   ├── result.go
│   │   └── result_test.go
│   ├── scanner/
│   │   ├── accuracy_test.go
│   │   ├── adaptive.go
│   │   ├── dialer_unix.go
│   │   ├── dialer_windows.go
│   │   ├── doc.go
│   │   ├── errno_unix.go
│   │   ├── errno_unix_test.go
│   │   ├── errno_windows.go
│   │   ├── errno_windows_test.go
│   │   ├── probe.go
│   │   ├── probe_test.go
│   │   ├── scanner.go
│   │   ├── scanner_test.go
│   │   ├── strategy.go
│   │   └── strategy_test.go
│   ├── simnet/
│   │   └── simnet.go
│   └── web/
│       ├── server.go
│       ├── server_test.go
│       └── static/
│           ├── app.js
│           ├── icon.svg
│           ├── index.html
│           └── style.css
├── .gitignore
├── Makefile
├── README.md
└── go.mod
```

---

## Prerequisites

- **Go:** `1.27.4` or newer (`go version`)
- **Git:** To clone the repository
- *(Optional)* `make` (Linux/macOS/Git Bash) for running `Makefile` targets

---

## Installation Instructions

Clone the repository and download/verify the module:

```bash
git clone https://github.com/Mohamed-Hany-coder/go-tcp-port-scanner.git
cd go-tcp-port-scanner
```

Install the `tcpscan` binary into your `$GOPATH/bin` (or `%USERPROFILE%\go\bin` on Windows):

```bash
go install ./cmd/tcpscan
```

---

## Build Instructions

**Linux / macOS (Bash):**

```bash
go build -o bin/tcpscan ./cmd/tcpscan
```

**Windows (PowerShell):**

```powershell
go build -o bin\tcpscan.exe .\cmd\tcpscan
```

**Using Make (Linux / macOS / Git Bash):**

```bash
make build
```

---

## Usage Examples

Run directly with `go run` (or substitute `./bin/tcpscan` / `.\bin\tcpscan.exe` after building):

```bash
# Scan a single port or range with defaults (timeout=1s, workers=100, format=text)
go run ./cmd/tcpscan -host 127.0.0.1 -ports 1-1000

# Scan specific ports on localhost
go run ./cmd/tcpscan -host localhost -ports 22,80,443

# Scan mixed ports with custom timeout and worker count
go run ./cmd/tcpscan -host 127.0.0.1 -ports 22,80,443,8000-8100 -timeout 500ms -workers 50

# Adaptive algorithm, common ports first, with live results
go run ./cmd/tcpscan -host 127.0.0.1 -ports 1-1024 -algorithm adaptive -order common -live

# Output structured JSON
go run ./cmd/tcpscan -host 127.0.0.1 -ports 80,443 -format json

# Display CLI help
go run ./cmd/tcpscan -h
```

---

## CLI Flags and Defaults

| Flag | Type | Default | Required | Description |
|---|---|---|---|---|
| `-host` | `string` | `""` | Yes | Target IPv4 address, IPv6 address, or hostname |
| `-ports` | `string` | `""` | Yes | Port numbers or ranges to scan (e.g. `80`, `22,80,443`, `1-1024`) |
| `-timeout` | `duration` | `1s` | No | Per-port TCP connection timeout (must be `> 0`) |
| `-workers` | `int` | `100` | No | Maximum ports probed at once (must be `> 0`) |
| `-algorithm` | `string` | `pool` | No | `sequential`, `batch`, `pool`, or `adaptive` |
| `-order` | `string` | `ascending` | No | `ascending`, `random`, or `common` |
| `-live` | `bool` | `false` | No | Show open ports and progress on stderr while scanning |
| `-retries` | `int` | `1` | No | Extra attempts for ports that time out (`0`-`10`); `0` is fastest |
| `-format` | `string` | `text` | No | Output format: `text` or `json` |

---

## Supported Port Formats

- **Single port:** `80`
- **Multiple ports:** `22,80,443`
- **Inclusive range:** `1-1024`
- **Mixed specification:** `22,80,443,8000-8100`

Validation rules enforced by `internal/ports`:
- Valid port range is `1` through `65535`.
- Range start cannot exceed range end (`start <= end`).
- Empty specs, empty comma entries (`80,,443`), non-numeric values, and multi-hyphen ranges (`1-2-3`) are rejected.
- Duplicate ports across entries or overlapping ranges are automatically deduplicated and sorted ascending.

---

## Example Terminal Output

Captured from running `go run ./cmd/tcpscan -host 127.0.0.1 -ports 18080,18081 -timeout 500ms -workers 10 -format text` against a local test listener on port `18080` (with `18081` closed):

```text
============================================

              GO TCP PORT SCANNER

============================================

Target: 127.0.0.1
Ports: 18080,18081
Algorithm: pool (port order: ascending)
Workers: 10 (peak used: 2)
Timeout: 500ms
Retries: 1
Duration: 3.0ms

--------------------------------------------
PORT       STATUS          LATENCY
--------------------------------------------
18080      OPEN            3.0ms
18081      CLOSED          3.0ms
--------------------------------------------

SCAN SUMMARY

Open:             1
Closed:           1
Timeout:          0
Unreachable:      0
Errors:           0
Total scanned:    2

============================================

Scan completed.
```

---

## JSON Output Example

Captured from running `go run ./cmd/tcpscan -host 127.0.0.1 -ports 18080,18081 -timeout 500ms -workers 10 -format json`:

```json
{
  "target": "127.0.0.1",
  "resolved_ip": "127.0.0.1",
  "config": {
    "ports_spec": "18080,18081",
    "workers": 10,
    "timeout": "500ms",
    "timeout_ms": 500,
    "retries": 1,
    "algorithm": "pool",
    "order": "ascending"
  },
  "started_at": "2026-12-04T04:13:24.0012468Z",
  "duration": "3.0ms",
  "duration_ms": 3,
  "peak_concurrency": 2,
  "results": [
    {
      "port": 18080,
      "status": "OPEN",
      "latency": "3.0ms",
      "latency_ms": 3,
      "attempts": 1
    },
    {
      "port": 18081,
      "status": "CLOSED",
      "latency": "3.0ms",
      "latency_ms": 3,
      "attempts": 1
    }
  ],
  "summary": {
    "open": 1,
    "closed": 1,
    "timeout": 0,
    "unreachable": 0,
    "errors": 0,
    "total_scanned": 2
  }
}
```

---

## Testing Instructions

Run the full suite, race detector, coverage, and static checks:

```bash
go test ./...
go test -race ./...
go test -cover ./...
go vet ./...
```

Or with `Makefile`:

```bash
make test
make test-race
make cover
make vet
make fmt-check
```

GitHub Actions runs the formatting check, `go vet`, all tests, and the race detector on every push and pull request, on both Linux and Windows. Windows matters because it reports refused connections differently (see `dialer_windows.go`).

---

## Known Limitations

- **Full TCP 3-Way Handshake:** Because `tcpscan` uses standard OS `connect()` (`net.Dialer.DialContext`) rather than raw SYN sockets, each open port completes a full TCP handshake and may be logged by listening target services.
- **Timeout Ambiguity:** A `TIMEOUT` result indicates no `SYN-ACK` or `RST` arrived before `-timeout` expired on any attempt—most often due to firewall packet filtering, packet loss, or unreachable routing—and does not prove a port is closed.
- **OS Socket & Descriptor Limits:** Very large `-workers` values on large port ranges may encounter OS file-descriptor limits (`ulimit -n` on Linux) or ephemeral port/connection rate limits.
- **Scope:** Performs TCP Connect port state discovery only; UDP scanning, raw SYN/stealth scanning, OS fingerprinting, and banner grabbing are intentionally omitted.

---

## Authorized Use Disclaimer

This software is intended strictly for educational purposes, network diagnostics, and authorized security testing. **Only scan hosts, ports, and networks that you own or have explicit written authorization to test.** Unauthorized port scanning may violate network usage policies or applicable laws.
