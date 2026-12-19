//go:build !windows

package scanner

import "net"

// newDefaultDialer returns the production dialer. Unix systems report a refused
// connection as soon as the RST arrives, so no socket tuning is needed.
func newDefaultDialer() *net.Dialer {
	return &net.Dialer{}
}
