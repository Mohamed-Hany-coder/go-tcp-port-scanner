//go:build windows

package scanner

import (
	"context"
	"net"
	"syscall"
	"time"
	"unsafe"
)

const (
	// sioTCPInitialRTO is the SIO_TCP_INITIAL_RTO socket control code.
	sioTCPInitialRTO = syscall.IOC_IN | syscall.IOC_VENDOR | 17
	// rtoUnspecified keeps the system's default initial retransmission timeout.
	rtoUnspecified = ^uint16(0)
	// noSynRetransmissions needs Windows 10 version 1709 or newer.
	noSynRetransmissions = ^uint8(1)
)

// tcpInitialRTOParameters mirrors the Winsock TCP_INITIAL_RTO_PARAMETERS struct.
type tcpInitialRTOParameters struct {
	rtt                   uint16
	maxSynRetransmissions uint8
}

// newDefaultDialer returns the production dialer for Windows.
//
// By default Windows answers a RST by sending the SYN again, so a closed port is
// only reported as refused after about two seconds. With a shorter scan timeout
// it would be misreported as TIMEOUT. Package net disables this for loopback
// targets only; this dialer disables it for every target. Lost packets are
// handled by the scanner's own retries instead.
//
// With a single SYN, Windows would also stop waiting after its default of about
// one second, so the attempt's own deadline is passed on as the time to wait.
// Windows caps that at about three seconds; Prober.probe covers longer timeouts.
func newDefaultDialer() *net.Dialer {
	return &net.Dialer{
		ControlContext: func(ctx context.Context, _, _ string, rawConn syscall.RawConn) error {
			wait := synWait(ctx)
			return rawConn.Control(func(fd uintptr) {
				// Best effort: if neither call works, dialing still succeeds
				// and closed ports are merely slower to detect.
				if setMaxSynRetransmissions(syscall.Handle(fd), wait, noSynRetransmissions) != nil {
					_ = setMaxSynRetransmissions(syscall.Handle(fd), rtoUnspecified, 1)
				}
			})
		},
	}
}

// synWait returns how many milliseconds Windows should wait for an answer. It is
// slightly longer than the time left in ctx, so that ctx always expires first.
func synWait(ctx context.Context) uint16 {
	deadline, ok := ctx.Deadline()
	if !ok {
		return rtoUnspecified
	}
	ms := time.Until(deadline).Milliseconds() + 500
	if ms <= 1000 {
		return rtoUnspecified // The system default is already long enough.
	}
	return uint16(min(ms, int64(rtoUnspecified)-1))
}

func setMaxSynRetransmissions(socket syscall.Handle, wait uint16, count uint8) error {
	params := tcpInitialRTOParameters{rtt: wait, maxSynRetransmissions: count}
	var returned uint32
	return syscall.WSAIoctl(
		socket, sioTCPInitialRTO,
		(*byte)(unsafe.Pointer(&params)), uint32(unsafe.Sizeof(params)),
		nil, 0, &returned, nil, 0,
	)
}
