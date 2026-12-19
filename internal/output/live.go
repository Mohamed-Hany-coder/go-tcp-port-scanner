package output

import (
	"fmt"
	"io"

	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/results"
	"github.com/Mohamed-Hany-coder/go-tcp-port-scanner/internal/scanner"
)

// LiveWriter prints open ports as they are found, plus a line at every 10%.
type LiveWriter struct {
	w          io.Writer
	nextReport int // percentage at which to print the next progress line
}

// NewLiveWriter returns a LiveWriter that writes to w.
func NewLiveWriter(w io.Writer) *LiveWriter {
	return &LiveWriter{w: w, nextReport: 10}
}

// Observe implements scanner.Observer.
func (l *LiveWriter) Observe(p scanner.Progress) {
	percent := p.Done * 100 / p.Total
	if p.Result.Status == results.StatusOpen {
		fmt.Fprintf(l.w, "[%3d%%] port %d OPEN (%s)\n", percent, p.Result.Port, formatLatency(p.Result.Latency))
	}
	if percent >= l.nextReport {
		fmt.Fprintf(l.w, "[%3d%%] %d/%d ports, %d running (limit %d), timeout %s\n",
			percent, p.Done, p.Total, p.Active, p.Limit, formatLatency(p.Timeout))
		l.nextReport = percent - percent%10 + 10
	}
}
