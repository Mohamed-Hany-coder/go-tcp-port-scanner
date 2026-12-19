//go:build !windows

package scanner

import "syscall"

var (
	errRefusedForTest  error = syscall.ECONNREFUSED
	hostUnreachableErr error = syscall.EHOSTUNREACH
	netUnreachableErr  error = syscall.ENETUNREACH
	osTimeoutErr       error = syscall.ETIMEDOUT
	resourceLimitErr   error = syscall.EMFILE
)
