# Go TCP Port Scanner (`tcpscan`)

A concurrent TCP Connect port scanner written in Go using only the Go standard library, supporting configurable port ranges, connection timeouts, bounded worker pools, and structured text/JSON output.

## Project Status

**Phase 1 (Repository & Project Initialization):** Repository initialized with Go `1.27.4` and modular package layout. Scanner implementation proceeds phase by phase.

## Architecture Overview

- `cmd/tcpscan`: Application entry point
- `internal/cli`: Command-line flag parsing
- `internal/config`: Configuration model and validation
- `internal/ports`: Port specification parsing and normalization
- `internal/results`: Scan result and summary domain types
- `internal/scanner`: Bounded concurrent TCP Connect scanning engine
- `internal/output`: Text and JSON output formatters

## Prerequisites

- Go `1.27.4` or newer

## Authorized Use Disclaimer

This tool performs standard TCP Connect scans (`connect()`) for network diagnostics and educational purposes. Only scan hosts and networks that you own or have explicit authorization to test.
