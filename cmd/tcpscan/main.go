package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/cli"
)

func main() {
	cfg, err := cli.ParseFlags(os.Args[1:], os.Stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Configuration validated: host=%s ports=%d timeout=%s workers=%d format=%s\n",
		cfg.Host, len(cfg.Ports), cfg.Timeout, cfg.Workers, cfg.Format)
}
