//go:build !windows

package scanner

import "syscall"

var (
	hostUnreachableErr error = syscall.EHOSTUNREACH
	netUnreachableErr  error = syscall.ENETUNREACH
	osTimeoutErr       error = syscall.ETIMEDOUT
	resourceLimitErr   error = syscall.EMFILE
)
