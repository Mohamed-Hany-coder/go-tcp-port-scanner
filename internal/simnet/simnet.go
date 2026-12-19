// Package simnet simulates scan targets without sending any network traffic. It
// is used by tests and by the simulated targets in the web interface.
package simnet

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

// Network is a simulated target. It implements scanner.Dialer.
type Network struct {
	RTT      time.Duration
	Open     func(port int) bool
	Filtered func(port int) bool // ports that never answer; nil for none
	Capacity int64               // simultaneous packets before loss; 0 for unlimited

	inTransit atomic.Int64
	packets   atomic.Int64
}

// Packets returns how many connection attempts the network has received.
func (n *Network) Packets() int64 { return n.packets.Load() }

// DialContext simulates one connection attempt to the port in address.
func (n *Network) DialContext(ctx context.Context, _, address string) (net.Conn, error) {
	_, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, fmt.Errorf("invalid port %q: %w", portText, err)
	}
	n.packets.Add(1)

	if n.Filtered != nil && n.Filtered(port) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if n.inTransit.Add(1) > n.Capacity && n.Capacity > 0 {
		n.inTransit.Add(-1)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer n.inTransit.Add(-1)

	select {
	case <-time.After(n.RTT):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if n.Open != nil && n.Open(port) {
		client, server := net.Pipe()
		_ = server.Close()
		return client, nil
	}
	return nil, fmt.Errorf("simulated connection: %w", syscall.ECONNREFUSED)
}

// Scenario is a named kind of simulated target.
type Scenario struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Scenarios lists the simulated targets. In all of them every 20th port is open.
func Scenarios() []Scenario {
	return []Scenario{
		{"firewalled", "Firewalled host", "Only open ports answer. All others stay silent."},
		{"overloaded", "Overloaded host", "Drops packets when more than 30 arrive at once."},
		{"filtered", "Partly filtered host", "1 in 10 ports never answers."},
		{"responsive", "Responsive host", "Every port answers."},
	}
}

// New returns a fresh network for a scenario ID, or false if it is unknown.
func New(id string) (*Network, bool) {
	open := func(port int) bool { return port%20 == 0 }
	n := &Network{RTT: 20 * time.Millisecond, Open: open}
	switch id {
	case "responsive":
	case "filtered":
		n.Filtered = func(port int) bool { return port%10 == 5 }
	case "firewalled":
		n.Filtered = func(port int) bool { return !open(port) }
	case "overloaded":
		n.Capacity = 30
	default:
		return nil, false
	}
	return n, true
}
