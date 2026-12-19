//go:build windows

package scanner

var (
	errRefusedForTest  error = wsaeconnrefused
	hostUnreachableErr error = wsaehostunreach
	netUnreachableErr  error = wsaenetunreach
	osTimeoutErr       error = wsaetimedout
	resourceLimitErr   error = wsaenobufs
)
