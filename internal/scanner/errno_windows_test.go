//go:build windows

package scanner

var (
	hostUnreachableErr error = wsaehostunreach
	netUnreachableErr  error = wsaenetunreach
	osTimeoutErr       error = wsaetimedout
	resourceLimitErr   error = wsaenobufs
)
