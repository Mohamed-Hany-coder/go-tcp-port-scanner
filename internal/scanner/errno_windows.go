//go:build windows

package scanner

import (
	"errors"
	"syscall"
)

// Winsock error codes that package syscall does not export.
const (
	wsaemfile       syscall.Errno = 10024
	wsaeaddrinuse   syscall.Errno = 10048 // all local ports are in use
	wsaenetunreach  syscall.Errno = 10051
	wsaenobufs      syscall.Errno = 10055
	wsaetimedout    syscall.Errno = 10060
	wsaeconnrefused syscall.Errno = 10061
	wsaehostunreach syscall.Errno = 10065
)

func isConnRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, wsaeconnrefused)
}

// isUnreachable reports whether the network said the target cannot be reached.
func isUnreachable(err error) bool {
	return errors.Is(err, wsaehostunreach) || errors.Is(err, wsaenetunreach)
}

// isOSTimeout reports whether the operating system itself gave up connecting.
// syscall.Errno.Timeout does not recognise WSAETIMEDOUT, so it is checked here.
func isOSTimeout(err error) bool {
	return errors.Is(err, wsaetimedout)
}

// isResourceLimit reports whether this machine, not the target, caused the
// failure by running out of sockets, buffers, or local ports.
func isResourceLimit(err error) bool {
	return errors.Is(err, wsaemfile) ||
		errors.Is(err, wsaenobufs) ||
		errors.Is(err, wsaeaddrinuse)
}
