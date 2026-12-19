package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

// DefaultGUIAddress is where the web interface listens unless told otherwise.
const DefaultGUIAddress = "127.0.0.1:8765"

// GUIOptions holds the settings of the gui command.
type GUIOptions struct {
	Address     string
	AddressSet  bool // whether the user chose the address
	OpenBrowser bool
}

// ParseGUIFlags parses the arguments that follow the gui command.
func ParseGUIFlags(args []string, stderr io.Writer) (GUIOptions, error) {
	var opts GUIOptions
	var noBrowser bool

	fs := flag.NewFlagSet("tcpscan gui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.Address, "addr", DefaultGUIAddress, "Local address for the web interface")
	fs.BoolVar(&noBrowser, "no-browser", false, "Do not open the browser automatically")
	if err := fs.Parse(args); err != nil {
		return GUIOptions{}, err
	}
	if fs.NArg() > 0 {
		return GUIOptions{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	fs.Visit(func(f *flag.Flag) { opts.AddressSet = opts.AddressSet || f.Name == "addr" })
	opts.OpenBrowser = !noBrowser
	return opts, nil
}
