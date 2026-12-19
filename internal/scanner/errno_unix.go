//go:build !windows

package scanner

import (
	"errors"
	"syscall"
)

func isConnRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED)
}

// isUnreachable reports whether the network said the target cannot be reached.
func isUnreachable(err error) bool {
	return errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH)
}

// isOSTimeout reports whether the operating system itself gave up connecting.
func isOSTimeout(err error) bool {
	return errors.Is(err, syscall.ETIMEDOUT)
}

// isResourceLimit reports whether this machine, not the target, caused the
// failure by running out of descriptors, buffers, or local ports.
func isResourceLimit(err error) bool {
	return errors.Is(err, syscall.EMFILE) ||
		errors.Is(err, syscall.ENFILE) ||
		errors.Is(err, syscall.ENOBUFS) ||
		errors.Is(err, syscall.EADDRNOTAVAIL)
}
