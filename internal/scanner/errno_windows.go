//go:build windows

package scanner

import (
	"errors"
	"syscall"
)

// wsaeconnrefused is Winsock error 10061 (WSAECONNREFUSED).
const wsaeconnrefused syscall.Errno = 10061

func isConnRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, wsaeconnrefused)
}
