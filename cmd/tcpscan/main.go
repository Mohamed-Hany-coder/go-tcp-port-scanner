package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/cli"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/config"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/output"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/scanner"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	// Without arguments, for example on a double-click, open the interface.
	if len(args) == 0 {
		return runGUI(ctx, nil, stdout, stderr)
	}
	if args[0] == "gui" {
		return runGUI(ctx, args[1:], stdout, stderr)
	}

	cfg, err := cli.ParseFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	s := scanner.New(nil, nil)
	var observe scanner.Observer
	if cfg.Live {
		observe = output.NewLiveWriter(stderr).Observe
	}
	report, scanErr := s.ScanLive(ctx, cfg, observe)
	if scanErr != nil && !errors.Is(scanErr, context.Canceled) {
		fmt.Fprintf(stderr, "Scan error: %v\n", scanErr)
		return 1
	}

	if writeErr := writeReport(stdout, cfg.Format, report); writeErr != nil {
		fmt.Fprintf(stderr, "Output error: %v\n", writeErr)
		return 1
	}

	if errors.Is(scanErr, context.Canceled) {
		fmt.Fprintln(stderr, "Scan interrupted by signal.")
		return 130
	}

	return 0
}

func writeReport(w io.Writer, format config.OutputFormat, report results.Report) error {
	switch format {
	case config.FormatText:
		return output.WriteText(w, report)
	case config.FormatJSON:
		return output.WriteJSON(w, report)
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
}
