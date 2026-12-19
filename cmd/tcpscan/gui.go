package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"runtime"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/cli"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/web"
)

// runGUI serves the web interface until ctx ends.
func runGUI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts, err := cli.ParseGUIFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	listener, err := web.Listen(opts.Address)
	if err != nil && !opts.AddressSet {
		listener, err = web.Listen("127.0.0.1:0") // The usual port is taken.
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	url := "http://" + listener.Addr().String()
	fmt.Fprintf(stdout, "TCP Port Scanner is running at %s\nPress Ctrl+C or close this window to stop it.\n", url)
	if opts.OpenBrowser {
		if err := openBrowser(url); err != nil {
			fmt.Fprintf(stderr, "Could not open the browser (%v). Open the address above yourself.\n", err)
		}
	}

	if err := web.Serve(ctx, listener); err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

// openBrowser opens url in the default browser.
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
